package sites

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/browser"
)

// Mangafire handles mangafire.* chapters and volumes in both paged (Swiper
// carousel) and long-strip modes. Both virtualize offscreen pages by removing
// or unloading their <img> elements, so the adapter steps through every slide
// or page slot and collects each image URL as it loads.
type Mangafire struct{}

const (
	mangafireCarousel  = ".reader-swiper, .swiper"
	mangafireSlide     = ".swiper-slide, .reader-swiper__slide"
	mangafireSlideDoc  = ".swiper .swiper-slide, .reader-swiper__slide"
	mangafireSlideImg  = ".swiper .swiper-slide img, .reader-swiper__slide img"
	mangafireStrip     = ".reader-strip"
	mangafireStripPage = ".reader-strip .reader-page"
	mangafireContainer = mangafireSlideDoc + ", " + mangafireStripPage
	// mangafireTimeout covers stepping through a whole volume.
	mangafireTimeout = 5 * time.Minute
	// mangafireSlideWait bounds the wait for one slide's images, so one page
	// that never loads does not stall the rest.
	mangafireSlideWait = 20 * time.Second
)

func init() { registered = append(registered, Mangafire{}) }

func (Mangafire) Name() string           { return "mangafire" }
func (Mangafire) Match(host string) bool { return hasLabel(host, "mangafire") }
func (Mangafire) NeedsBrowser() bool     { return true }
func (Mangafire) Container() string      { return mangafireContainer }

// mangafireDetect describes which reader mode is active and how many slides or
// slots it contains.
type mangafireDetect struct {
	Mode  string `json:"mode"`
	Count int    `json:"count"`
}

// mangafirePage represents one collected page image URL and its 1-based page
// number (or 0 if unnumbered).
type mangafirePage struct {
	URL string `json:"url"`
	Num int    `json:"num"`
}

func (Mangafire) LoadAll(ctx context.Context, p *browser.Page) ([]string, error) {
	if err := WaitFor(p, mangafireSlideImg+", "+mangafireStripPage+" img", 45*time.Second); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	detectJS := fmt.Sprintf(`(() => {
		const carousel = document.querySelector(%q)
		if (carousel && carousel.swiper) {
			return { mode: 'swiper', count: carousel.querySelectorAll(%q).length }
		}
		if (document.querySelector(%q)) {
			return { mode: 'strip', count: document.querySelectorAll(%q).length }
		}
		return { mode: '', count: 0 }
	})()`, mangafireCarousel, mangafireSlide, mangafireStrip, mangafireStripPage)

	detected, err := browser.Eval[mangafireDetect](p, detectJS)
	if err != nil {
		return nil, fmt.Errorf("step through the reader: %w", err)
	}
	if detected.Mode == "" {
		return nil, errors.New("step through the reader: neither the paged nor long-strip reader was found")
	}
	if detected.Count == 0 {
		return nil, errors.New("found no pages in the reader")
	}

	deadline := time.Now().Add(mangafireTimeout)
	seen := make(map[string]bool)
	var collected []mangafirePage

	for i := 0; i < detected.Count; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return nil, fmt.Errorf("the reader was still loading after %s", mangafireTimeout)
		}
		waitMs := min(mangafireSlideWait, rem).Milliseconds()

		var stepJS string
		if detected.Mode == "swiper" {
			stepJS = mangafireSwiperStepJS(i, waitMs)
		} else {
			stepJS = mangafireStripStepJS(i, waitMs)
		}
		items, err := browser.Eval[[]mangafirePage](p, stepJS)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("step through the reader: %w", err)
		}
		for _, item := range items {
			if item.URL != "" && !seen[item.URL] {
				seen[item.URL] = true
				collected = append(collected, item)
			}
		}
		ReportProgress(ctx, i+1, detected.Count)
	}

	if detected.Mode == "swiper" {
		_, _ = browser.Eval[any](p, fmt.Sprintf("document.querySelector(%q)?.swiper?.slideTo(0, 0)", mangafireCarousel))
	}

	allNumbered := true
	for _, c := range collected {
		if c.Num <= 0 {
			allNumbered = false
			break
		}
	}
	if allNumbered {
		slices.SortStableFunc(collected, func(a, b mangafirePage) int {
			return cmp.Compare(a.Num, b.Num)
		})
	}

	urls := make([]string, len(collected))
	numbers := make([]int, len(collected))
	for i, c := range collected {
		urls[i] = c.URL
		numbers[i] = c.Num
	}
	if len(urls) == 0 {
		return nil, errors.New("found no pages in the reader")
	}
	expected := 0
	if detected.Mode == "strip" {
		expected = detected.Count
	}
	if missing := missingPages(numbers, expected); len(missing) > 0 {
		return nil, fmt.Errorf("pages %s did not load", strings.Join(missing, ", "))
	}
	return urls, nil
}

func mangafireSwiperStepJS(index int, waitMs int64) string {
	return fmt.Sprintf(`(async () => {
		const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
		const carousel = document.querySelector(%q)
		const swiper = carousel && carousel.swiper
		const slide = carousel ? carousel.querySelectorAll(%q)[%d] : null
		if (!swiper || !slide) return []
		swiper.slideTo(%d, 0)
		const deadline = Date.now() + %d
		let imgs = []
		while (true) {
			imgs = [...slide.querySelectorAll('img')]
			if (slide.matches('.reader-swiper__end') || slide.querySelector('.reader-end, .reader-ending, .reader__end')) break
			if (imgs.length && imgs.every((im) => im.complete && im.naturalWidth > 0)) break
			if (Date.now() >= deadline) break
			await sleep(100)
		}
		const out = []
		for (const im of imgs) {
			const url = im.currentSrc || im.src
			if (!url) continue
			const m = /\d+/.exec(im.alt || '')
			out.push({ url, num: m ? Number(m[0]) : 0 })
		}
		return out
	})()`, mangafireCarousel, mangafireSlide, index, index, waitMs)
}

func mangafireStripStepJS(index int, waitMs int64) string {
	return fmt.Sprintf(`(async () => {
		const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
		const slot = document.querySelectorAll(%q)[%d]
		if (!slot) return []
		slot.scrollIntoView({ block: 'center', behavior: 'instant' })
		const deadline = Date.now() + %d
		let im = null
		while (true) {
			im = slot.querySelector('img')
			if (im && im.complete && im.naturalWidth > 0) break
			if (Date.now() >= deadline) break
			await sleep(100)
		}
		if (!im || !im.complete || im.naturalWidth <= 0) return []
		const url = im.currentSrc || im.src
		if (!url) return []
		const rawIdx = slot.dataset.index
		const idx = rawIdx !== undefined && rawIdx !== '' ? Number(rawIdx) : NaN
		const m = /\d+/.exec(im.alt || '')
		const num = Number.isInteger(idx) && idx >= 0 ? idx + 1 : (m ? Number(m[0]) : %d)
		return [{ url, num }]
	})()`, mangafireStripPage, index, waitMs, index+1)
}

// missingPages lists the numbers absent from a sorted run that should be
// 1, 2, ... max(highest, expected). Unnumbered pages (0) are not checked.
func missingPages(numbers []int, expected int) []string {
	have := make(map[int]bool, len(numbers))
	highest := expected
	for _, n := range numbers {
		if n <= 0 {
			return nil
		}
		have[n] = true
		highest = max(highest, n)
	}
	var missing []string
	for n := 1; n <= highest; n++ {
		if !have[n] {
			missing = append(missing, fmt.Sprint(n))
		}
	}
	return missing
}

var mangafireNumRe = regexp.MustCompile(`\d+(?:\.\d+)?`)

const (
	mangafirePollInterval = 150 * time.Millisecond
	mangafirePageTimeout  = 10 * time.Second
	mangafireMaxPages     = 100
)

// IsSeriesURL reports whether rawURL points to a Mangafire series/title page.
func (m Mangafire) IsSeriesURL(rawURL string) bool {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return false
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || !m.Match(u.Hostname()) {
		return false
	}
	var segs []string
	for _, seg := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if seg != "" {
			segs = append(segs, seg)
		}
	}
	return len(segs) == 2 && (strings.EqualFold(segs[0], "title") || strings.EqualFold(segs[0], "manga"))
}

type mangafireMeta struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

type mangafireRawItem struct {
	URL   string `json:"url"`
	Label string `json:"label"`
	Title string `json:"title"`
}

type mangafireRawPage struct {
	Items      []mangafireRawItem `json:"items"`
	FirstHref  string             `json:"firstHref"`
	ActivePage string             `json:"activePage"`
}

type mangafireNavState struct {
	FirstHref  string `json:"firstHref"`
	ActivePage string `json:"activePage"`
}

type mangafireVolumesState struct {
	HasVolumeCard bool   `json:"hasVolumeCard"`
	HasChapters   bool   `json:"hasChapters"`
	HasPanel      bool   `json:"hasPanel"`
	PanelHTML     string `json:"panelHTML"`
}

// ListSeries discovers the series title, URL, chapters, and volumes on a
// Mangafire series page, handling chapter/volume tabs and pagination.
func (Mangafire) ListSeries(ctx context.Context, p *browser.Page) (SeriesInfo, error) {
	if err := ctx.Err(); err != nil {
		return SeriesInfo{}, err
	}
	if err := WaitFor(p, "section.chapters .chapter__num, a.volume-card", 45*time.Second); err != nil {
		if ctx.Err() != nil {
			return SeriesInfo{}, ctx.Err()
		}
		return SeriesInfo{}, err
	}
	if err := ctx.Err(); err != nil {
		return SeriesInfo{}, err
	}

	meta, err := browser.Eval[mangafireMeta](p, `(() => ({
		title: (document.querySelector('h1.hero__title')?.textContent || '').trim() || document.title.trim(),
		url: location.href,
	}))()`)
	if err != nil {
		return SeriesInfo{}, fmt.Errorf("read series metadata: %w", err)
	}

	// Ensure Chapters tab is active if present.
	clickedChapters, err := browser.Eval[bool](p, `(() => {
		const tabs = [...document.querySelectorAll('section.chapters .section-tabs button[role="tab"]')]
		const tab = tabs.find((b) => /\bchapters\b/i.test((b.textContent || '').trim()))
		if (tab && tab.getAttribute('aria-selected') !== 'true') {
			tab.click()
			return true
		}
		return false
	})()`)
	if err != nil {
		return SeriesInfo{}, fmt.Errorf("select chapters tab: %w", err)
	}
	if clickedChapters {
		if err := mangafireWaitSelector(ctx, p, "div.chapters__list a.chapter__num", 5*time.Second); err != nil {
			return SeriesInfo{}, err
		}
	}

	chaptersItemsExpr := `[...document.querySelectorAll('div.chapters__list > div.chapter')].flatMap((row) => {
		const a = row.querySelector('a.chapter__num')
		if (!a || !a.href) return []
		const label = (row.querySelector('span.chapter__label')?.textContent || a.textContent || '').trim()
		const title = (row.querySelector('span.chapter__name')?.textContent || '').trim()
		return [{ url: a.href, label, title }]
	})`
	chapters, err := mangafireCollectPaginated(ctx, p, "chapter", "div.chapters__list a.chapter__num", chaptersItemsExpr)
	if err != nil {
		return SeriesInfo{}, err
	}

	// Switch to Volumes tab if present and collect volumes.
	hasVolumesTab, err := browser.Eval[bool](p, `(() => {
		const tabs = [...document.querySelectorAll('section.chapters .section-tabs button[role="tab"]')]
		const volTab = tabs.find((b) => /volumes/i.test((b.textContent || '').trim()))
		if (!volTab) return false
		volTab.click()
		return true
	})()`)
	if err != nil {
		return SeriesInfo{}, fmt.Errorf("select volumes tab: %w", err)
	}

	var volumes []SeriesItem
	if hasVolumesTab {
		if err := mangafireWaitVolumes(ctx, p, mangafirePageTimeout); err != nil {
			return SeriesInfo{}, err
		}
		volumesItemsExpr := `[...document.querySelectorAll('a.card.volume-card')].flatMap((a) => {
			if (!a.href) return []
			const label = (a.querySelector('div.card__title')?.textContent || a.textContent || '').trim()
			return [{ url: a.href, label, title: '' }]
		})`
		volumes, err = mangafireCollectPaginated(ctx, p, "volume", "a.card.volume-card", volumesItemsExpr)
		if err != nil {
			return SeriesInfo{}, err
		}
	}

	SortSeriesItems(chapters)
	SortSeriesItems(volumes)

	return SeriesInfo{
		Site:     "mangafire",
		Title:    meta.Title,
		URL:      meta.URL,
		Chapters: chapters,
		Volumes:  volumes,
	}, nil
}

func mangafireCollectPaginated(ctx context.Context, p *browser.Page, kind, firstSelector, itemsExpr string) ([]SeriesItem, error) {
	seen := make(map[string]bool)
	var items []SeriesItem
	extractJS := mangafireExtractPageJS(itemsExpr, firstSelector)

	for pageNum := 1; pageNum <= mangafireMaxPages; pageNum++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		raw, err := browser.Eval[mangafireRawPage](p, extractJS)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("extract %s page %d: %w", kind, pageNum, err)
		}
		for _, r := range raw.Items {
			if r.URL == "" || seen[r.URL] {
				continue
			}
			seen[r.URL] = true
			items = append(items, SeriesItem{
				Kind:   kind,
				Number: mangafireNumRe.FindString(r.Label),
				Label:  r.Label,
				Title:  r.Title,
				URL:    r.URL,
			})
		}

		clicked, err := browser.Eval[bool](p, mangafireClickNextPageJS(pageNum))
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("advance %s pagination from page %d: %w", kind, pageNum, err)
		}
		if !clicked {
			break
		}

		changed, err := mangafireWaitPageChange(ctx, p, firstSelector, raw.FirstHref, raw.ActivePage, mangafirePageTimeout)
		if err != nil {
			return nil, err
		}
		if !changed {
			break
		}
	}
	return items, nil
}

func mangafireNavStateJS(firstSelector string) string {
	return fmt.Sprintf(`(() => {
		const firstHref = document.querySelector(%q)?.href || ''
		const nav = document.querySelector('section.chapters nav.pagination') || document.querySelector('nav.pagination')
		const active = nav ? [...nav.querySelectorAll('button.pagination__page')].find((b) =>
			b.getAttribute('aria-current') === 'page' ||
			b.getAttribute('aria-current') === 'true' ||
			[...b.classList].some((c) => c.includes('active')) ||
			b.disabled
		) : null
		return { firstHref, activePage: active ? active.textContent.trim() : '' }
	})()`, firstSelector)
}

func mangafireExtractPageJS(itemsExpr, firstSelector string) string {
	return fmt.Sprintf(`(() => {
		const items = (%s)
		const navState = %s
		return { items, firstHref: navState.firstHref, activePage: navState.activePage }
	})()`, itemsExpr, mangafireNavStateJS(firstSelector))
}

func mangafireClickNextPageJS(pageNum int) string {
	return fmt.Sprintf(`(() => {
		const nav = document.querySelector('section.chapters nav.pagination') || document.querySelector('nav.pagination')
		if (!nav) return false
		const isEnabled = (el) => el && !el.disabled && el.getAttribute('aria-disabled') !== 'true' && !el.classList.contains('disabled')
		const pages = [...nav.querySelectorAll('button.pagination__page')]
		const targetText = String(%d)
		let nextBtn = pages.find((b) => b.textContent.trim() === targetText && isEnabled(b))
		if (!nextBtn) {
			const isActive = (b) =>
				b.getAttribute('aria-current') === 'page' ||
				b.getAttribute('aria-current') === 'true' ||
				[...b.classList].some((c) => c.includes('active')) ||
				b.disabled
			let activeIdx = pages.findIndex(isActive)
			if (activeIdx < 0) {
				const curText = String(%d)
				activeIdx = pages.findIndex((b) => b.textContent.trim() === curText)
			}
			if (activeIdx >= 0) {
				const activeBtn = pages[activeIdx]
				const sib = activeBtn.nextElementSibling
				if (sib && sib.tagName === 'BUTTON' && isEnabled(sib)) {
					const txt = sib.textContent.trim()
					const isNextArrow = txt !== '' || sib.matches('[aria-label*="next" i], .pagination__next, [rel="next"]')
					if (isNextArrow) nextBtn = sib
				}
				if (!nextBtn) {
					const arrows = [...nav.querySelectorAll('button.pagination__next, button[aria-label*="next" i]')]
					nextBtn = arrows.find((b) => isEnabled(b) && (activeBtn.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0)
				}
			}
		}
		if (!nextBtn) return false
		nextBtn.click()
		return true
	})()`, pageNum+1, pageNum)
}

func mangafireWaitPageChange(ctx context.Context, p *browser.Page, firstSelector, prevFirstHref, prevActivePage string, timeout time.Duration) (bool, error) {
	stateJS := mangafireNavStateJS(firstSelector)

	deadline := time.Now().Add(timeout)
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		state, err := browser.Eval[mangafireNavState](p, stateJS)
		if err != nil {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			return false, err
		}
		if (state.FirstHref != "" && state.FirstHref != prevFirstHref) ||
			(prevActivePage != "" && state.ActivePage != "" && state.ActivePage != prevActivePage) {
			return true, nil
		}
		if time.Now().After(deadline) {
			return false, nil
		}
		if err := mangafireSleep(ctx, mangafirePollInterval); err != nil {
			return false, err
		}
	}
}

func mangafireWaitSelector(ctx context.Context, p *browser.Page, selector string, timeout time.Duration) error {
	checkJS := fmt.Sprintf(`Boolean(document.querySelector(%q))`, selector)
	deadline := time.Now().Add(timeout)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		found, err := browser.Eval[bool](p, checkJS)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if found || time.Now().After(deadline) {
			return nil
		}
		if err := mangafireSleep(ctx, mangafirePollInterval); err != nil {
			return err
		}
	}
}

func mangafireWaitVolumes(ctx context.Context, p *browser.Page, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	lastPanelHTML := ""
	stableCount := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		state, err := browser.Eval[mangafireVolumesState](p, `(() => {
			const panel = document.querySelector('.chapters__panel')
			return {
				hasVolumeCard: Boolean(document.querySelector('a.card.volume-card')),
				hasChapters: Boolean(document.querySelector('div.chapters__list')),
				hasPanel: Boolean(panel),
				panelHTML: panel ? panel.innerHTML : '',
			}
		})()`)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if state.HasVolumeCard {
			return nil
		}
		if !state.HasChapters && state.HasPanel {
			if state.PanelHTML == lastPanelHTML {
				stableCount++
			} else {
				lastPanelHTML = state.PanelHTML
				stableCount = 0
			}
			if stableCount >= 4 {
				return nil
			}
		} else {
			stableCount = 0
		}
		if time.Now().After(deadline) {
			return nil
		}
		if err := mangafireSleep(ctx, mangafirePollInterval); err != nil {
			return err
		}
	}
}

func mangafireSleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
