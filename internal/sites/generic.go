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
	return nil, ScrollToEnd(p, "", scrollTimeout)
}

// ScrollToEnd scrolls the page, or the element matching scroller, one screen
// at a time until the bottom stops moving, then waits for the images to
// finish loading. Lazy loaders only fetch images that come into view. If the
// element does not scroll in the current layout, the page is scrolled.
func ScrollToEnd(p *browser.Page, scroller string, timeout time.Duration) error {
	js := fmt.Sprintf(`(async () => {
		const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
		const scrolls = (e) => e && e.scrollHeight > e.clientHeight + 1 && /(auto|scroll)/.test(getComputedStyle(e).overflowY)
		const wanted = %q ? document.querySelector(%q) : null
		const el = scrolls(wanted) ? wanted : document.scrollingElement
		const deadline = Date.now() + %d
		let lastHeight = -1, stable = 0
		while (Date.now() < deadline) {
			el.scrollBy(0, el.clientHeight || window.innerHeight)
			await sleep(250)
			const atBottom = el.scrollTop + el.clientHeight >= el.scrollHeight - 2
			if (atBottom && el.scrollHeight === lastHeight) {
				if (++stable >= 3) break
			} else {
				stable = 0
			}
			lastHeight = el.scrollHeight
		}
		while (Date.now() < deadline && [...document.images].some((i) => i.src && !i.complete)) {
			await sleep(200)
		}
		return Date.now() < deadline
	})()`, scroller, scroller, timeout.Milliseconds())
	finished, err := browser.Eval[bool](p, js)
	if err != nil {
		return fmt.Errorf("scroll page: %w", err)
	}
	if !finished {
		return fmt.Errorf("page still loading after %s", timeout)
	}
	return nil
}
