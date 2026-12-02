package sites

import (
	"context"
	"fmt"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/browser"
)

// scrollTimeout bounds how long a page may take to load all its images.
const scrollTimeout = 90 * time.Second

// Generic handles any site: it reads plain HTML, and in the browser it
// scrolls to the end so lazy-loaded images load.
type Generic struct{}

func (Generic) Name() string           { return "generic" }
func (Generic) Match(host string) bool { return true }
func (Generic) NeedsBrowser() bool     { return false }
func (Generic) Container() string      { return "" }

func (Generic) LoadAll(ctx context.Context, p *browser.Page) ([]string, error) {
	return nil, ScrollToEndWithProgress(ctx, p, "", "", scrollTimeout)
}

// ScrollToEnd scrolls the page, or the element matching scroller, one screen
// at a time until the bottom stops moving, then waits for the images to
// finish loading. Lazy loaders only fetch images that come into view. If the
// element does not scroll in the current layout, the page is scrolled.
func ScrollToEnd(p *browser.Page, scroller string, timeout time.Duration) error {
	return ScrollToEndWithProgress(context.Background(), p, scroller, "", timeout)
}

type scrollState struct {
	AtBottom    bool `json:"atBottom"`
	Height      int  `json:"height"`
	Top         int  `json:"top"`
	View        int  `json:"view"`
	Slots       int  `json:"slots"`
	Loaded      int  `json:"loaded"`
	PendingImgs int  `json:"pendingImgs"`
}

// ScrollToEndWithProgress scrolls the page (or scroller element) one viewport
// at a time, reporting progress to ctx via ReportProgress, until the bottom
// stabilizes and all images finish loading. If slotSelector is non-empty,
// progress reports loaded slots out of total slots; otherwise it reports the
// scrolled pixel position out of total scroll height.
func ScrollToEndWithProgress(ctx context.Context, p *browser.Page, scroller, slotSelector string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	scrollJS := buildScrollJS(scroller, slotSelector, true)
	pollJS := buildScrollJS(scroller, slotSelector, false)

	lastHeight := -1
	stable := 0
	var state scrollState

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if time.Until(deadline) <= 0 {
			return fmt.Errorf("page still loading after %s", timeout)
		}
		var err error
		state, err = browser.Eval[scrollState](p, scrollJS)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("scroll page: %w", err)
		}
		reportScrollProgress(ctx, state)
		if state.AtBottom && state.Height == lastHeight {
			stable++
			if stable >= 3 {
				break
			}
		} else {
			stable = 0
		}
		lastHeight = state.Height

		if err := sleepWithContext(ctx, min(250*time.Millisecond, time.Until(deadline))); err != nil {
			return err
		}
	}

	for state.PendingImgs > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return fmt.Errorf("page still loading after %s", timeout)
		}
		if err := sleepWithContext(ctx, min(200*time.Millisecond, rem)); err != nil {
			return err
		}
		var err error
		state, err = browser.Eval[scrollState](p, pollJS)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("scroll page: %w", err)
		}
		reportScrollProgress(ctx, state)
	}
	return nil
}

func buildScrollJS(scroller, slotSelector string, doScroll bool) string {
	return fmt.Sprintf(`(() => {
		const scrolls = (e) => e && e.scrollHeight > e.clientHeight + 1 && /(auto|scroll)/.test(getComputedStyle(e).overflowY)
		const wanted = %q ? document.querySelector(%q) : null
		const el = scrolls(wanted) ? wanted : (document.scrollingElement || document.documentElement)
		if (%t) {
			el.scrollBy(0, el.clientHeight || window.innerHeight)
		}
		const height = Math.round(el.scrollHeight || 0)
		const top = Math.round(el.scrollTop || 0)
		const view = Math.round(el.clientHeight || window.innerHeight || 0)
		const atBottom = el.scrollTop + el.clientHeight >= el.scrollHeight - 2
		let slots = 0
		let loaded = 0
		if (%q) {
			const slotEls = [...document.querySelectorAll(%q)]
			slots = slotEls.length
			loaded = slotEls.filter((s) => [...s.querySelectorAll('img')].some((i) => i.complete && i.naturalWidth > 0)).length
		}
		const pendingImgs = [...document.images].filter((i) => i.src && !i.complete).length
		return { atBottom, height, top, view, slots, loaded, pendingImgs }
	})()`, scroller, scroller, doScroll, slotSelector, slotSelector)
}

func reportScrollProgress(ctx context.Context, s scrollState) {
	if s.Slots > 0 {
		ReportProgress(ctx, s.Loaded, s.Slots)
	} else if s.Height > 0 {
		ReportProgress(ctx, min(s.Height, s.Top+s.View), s.Height)
	}
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
