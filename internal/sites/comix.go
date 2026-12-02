package sites

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/browser"
)

// Comix handles comix.* chapters. The reader is a script-built long strip
// that scrolls inside its own element and only adds a page's <img> once the
// page comes near the view; loaded pages stay in the DOM.
type Comix struct{}

const (
	comixScroller = ".rpage-main"
	// comixSlot holds one page. Comments also sit inside the reader, so
	// extraction is limited to the slots.
	comixSlot = ".rpage-page"

	comixMaxSeriesPages = 100
	comixPageWait       = 10 * time.Second
	comixPollInterval   = 150 * time.Millisecond
)

var (
	_ SeriesLister = Comix{}

	comixNumberRe = regexp.MustCompile(`\d+(?:\.\d+)?`)
)

func init() { registered = append(registered, Comix{}) }

func (Comix) Name() string           { return "comix" }
func (Comix) Match(host string) bool { return hasLabel(host, "comix") }
func (Comix) NeedsBrowser() bool     { return true }
func (Comix) Container() string      { return comixSlot }

// IsSeriesURL reports whether rawURL points to a Comix series page (/title/<slug>).
func (c Comix) IsSeriesURL(rawURL string) bool {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return false
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || !c.Match(u.Hostname()) {
		return false
	}
	var segs []string
	for _, seg := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if seg != "" {
			segs = append(segs, seg)
		}
	}
	return len(segs) == 2 && strings.EqualFold(segs[0], "title")
}

func (Comix) LoadAll(ctx context.Context, p *browser.Page) ([]string, error) {
	if err := WaitFor(p, comixSlot+" img", 45*time.Second); err != nil {
		return nil, err
	}
	if err := ScrollToEndWithProgress(ctx, p, comixScroller, comixSlot, 2*time.Minute); err != nil {
		return nil, err
	}
	return nil, EverySlotHasImage(p, comixSlot)
}

type comixSeriesMeta struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

type comixChapterRow struct {
	URL   string `json:"url"`
	Label string `json:"label"`
	Title string `json:"title"`
	Group string `json:"group"`
}

type comixNextResult struct {
	HasNext    bool   `json:"hasNext"`
	PrevHref   string `json:"prevHref"`
	PrevActive string `json:"prevActive"`
}

// ListSeries extracts all paginated chapters from a Comix series page.
func (c Comix) ListSeries(ctx context.Context, p *browser.Page) (SeriesInfo, error) {
	if err := WaitFor(p, ".mpage__chapters ul.mchap-list li.mchap-item a.mchap-row__primary", 45*time.Second); err != nil {
		return SeriesInfo{}, err
	}
	if err := ctx.Err(); err != nil {
		return SeriesInfo{}, err
	}

	meta, err := browser.Eval[comixSeriesMeta](p, `(() => ({
		title: document.querySelector('h1.mpage__title')?.textContent?.trim() || document.title || '',
		url: location.href || '',
	}))()`)
	if err != nil {
		return SeriesInfo{}, fmt.Errorf("read series metadata: %w", err)
	}

	seen := make(map[string]bool)
	chapters := []SeriesItem{}

	for pageNum := 1; pageNum <= comixMaxSeriesPages; pageNum++ {
		if err := ctx.Err(); err != nil {
			return SeriesInfo{}, err
		}

		rows, err := browser.Eval[[]comixChapterRow](p, `(() => {
			const out = []
			for (const item of document.querySelectorAll('ul.mchap-list > li.mchap-item')) {
				const a = item.querySelector('a.mchap-row__primary')
				if (!a || !a.href) continue
				out.push({
					url: a.href,
					label: a.querySelector('.mchap-row__ch')?.textContent?.trim() || '',
					title: a.querySelector('.mchap-row__title')?.textContent?.trim() || '',
					group: item.querySelector('.mchap-row__group span')?.textContent?.trim()
						|| item.querySelector('.mchap-row__group')?.textContent?.trim()
						|| '',
				})
			}
			return out
		})()`)
		if err != nil {
			if ctx.Err() != nil {
				return SeriesInfo{}, ctx.Err()
			}
			return SeriesInfo{}, fmt.Errorf("extract chapters on page %d: %w", pageNum, err)
		}

		for _, row := range rows {
			if row.URL == "" || seen[row.URL] {
				continue
			}
			seen[row.URL] = true
			chapters = append(chapters, SeriesItem{
				Kind:   "chapter",
				Number: comixNumberRe.FindString(row.Label),
				Label:  row.Label,
				Title:  row.Title,
				Group:  row.Group,
				URL:    row.URL,
			})
		}

		nextJS := fmt.Sprintf(`(() => {
			const pager = document.querySelector('nav.npager')
			if (!pager) return { hasNext: false, prevHref: '', prevActive: '' }
			const isEnabled = (b) => !b.disabled && b.getAttribute('aria-disabled') !== 'true'
			const targetText = String(%d)
			let nextBtn = [...pager.querySelectorAll('button.npager__num')].find(
				(b) => isEnabled(b) && (b.textContent || '').trim() === targetText
			)
			if (!nextBtn) {
				const active = pager.querySelector('button.npager__num.is-active, [aria-current="page"]')
				if (active) {
					nextBtn = [...pager.querySelectorAll('button')].find((b) => {
						if (!isEnabled(b)) return false
						const txt = (b.textContent || '').trim()
						if (txt === '...' || txt === '…') return false
						return (active.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0
					})
				}
			}
			if (!nextBtn) return { hasNext: false, prevHref: '', prevActive: '' }
			const prevHref = document.querySelector('ul.mchap-list > li.mchap-item a.mchap-row__primary')?.href || ''
			const prevActive = pager.querySelector('button.npager__num.is-active, [aria-current="page"]')?.textContent?.trim() || ''
			// Direct JS click avoids pointer simulation that can trigger ad popups.
			nextBtn.click()
			return { hasNext: true, prevHref, prevActive }
		})()`, pageNum+1)

		nextRes, err := browser.Eval[comixNextResult](p, nextJS)
		if err != nil {
			if ctx.Err() != nil {
				return SeriesInfo{}, ctx.Err()
			}
			return SeriesInfo{}, fmt.Errorf("advance chapter page %d: %w", pageNum, err)
		}
		if !nextRes.HasNext {
			break
		}

		if err := waitForComixPageChange(ctx, p, nextRes.PrevHref, nextRes.PrevActive); err != nil {
			return SeriesInfo{}, fmt.Errorf("wait for chapter page %d: %w", pageNum+1, err)
		}
		select {
		case <-ctx.Done():
			return SeriesInfo{}, ctx.Err()
		case <-time.After(350 * time.Millisecond):
		}
	}

	SortSeriesItems(chapters)
	return SeriesInfo{
		Site:     c.Name(),
		Title:    meta.Title,
		URL:      meta.URL,
		Chapters: chapters,
		Volumes:  []SeriesItem{},
	}, nil
}

func waitForComixPageChange(ctx context.Context, p *browser.Page, prevHref, prevActive string) error {
	checkJS := fmt.Sprintf(`(() => {
		const curHref = document.querySelector('ul.mchap-list > li.mchap-item a.mchap-row__primary')?.href || ''
		const curActive = document.querySelector('nav.npager button.npager__num.is-active, nav.npager [aria-current="page"]')?.textContent?.trim() || ''
		const prevHref = %q
		const prevActive = %q
		if (curHref !== '' && curHref !== prevHref) return true
		if (curHref !== '' && prevActive !== '' && curActive !== '' && curActive !== prevActive) return true
		return false
	})()`, prevHref, prevActive)

	deadline := time.Now().Add(comixPageWait)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		changed, err := browser.Eval[bool](p, checkJS)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if changed {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after %s", comixPageWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(comixPollInterval):
		}
	}
}
