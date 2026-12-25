package sites

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strconv"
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
)

// Limits for reading a series page. Variables so tests can lower them.
var (
	// comixMaxSeriesPages only stops a pager that never ends; the longest
	// series have a few hundred pages.
	comixMaxSeriesPages = 2000
	// comixPagePause keeps paging gentle: Comix starts refusing requests
	// when the pages are read quickly.
	comixPagePause = time.Second
	comixPageWait  = 10 * time.Second
	// comixRetryWaits are the extra waits before a page that did not appear
	// is asked for again.
	comixRetryWaits   = []time.Duration{5 * time.Second, 15 * time.Second}
	comixListWait     = 45 * time.Second
	comixPollInterval = 150 * time.Millisecond
	// comixCheckWait is how long the user gets to complete a security check.
	comixCheckWait = 5 * time.Minute
	// comixReloadWait bounds how long the page may be out of reach after one.
	comixReloadWait = 5 * time.Second
	// comixVisible reports whether the user can see the page to do so.
	comixVisible = (*browser.Page).Visible
)

var (
	_ SeriesLister = Comix{}

	comixNumberRe = regexp.MustCompile(`\d+(?:\.\d+)?`)

	// errComixCheck is shown to the user as it is.
	errComixCheck        = errors.New(`Comix is asking for a security check. Tick "Show browser window", try again, and complete the check in the window that opens`)
	errComixCheckTimeout = errors.New("the Comix security check was not completed in time. Try again, and complete it in the browser window")

	errComixTimeout = errors.New("timed out")
	errComixTooLong = errors.New("too many chapter pages")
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
	// A check that comes up while scrolling leaves pages empty, so the reader
	// is scrolled again once the user has completed it.
	const tries = 3
	for try := 1; ; try++ {
		err := comixWait(ctx, p, comixListWait, func(s comixState) bool { return s.Reader && !s.Check })
		if errors.Is(err, errComixTimeout) {
			return nil, fmt.Errorf("the reader did not appear within %s. Try again later, or tick \"Show browser window\" to see what Comix shows", comixListWait)
		}
		if err != nil {
			return nil, err
		}
		if try > 1 {
			if _, err := browser.Eval[bool](p, fmt.Sprintf(`(() => {
				document.querySelector(%q)?.scrollTo(0, 0)
				window.scrollTo(0, 0)
				return true
			})()`, comixScroller)); err != nil {
				return nil, err
			}
		}

		err = ScrollToEndWithProgress(ctx, p, comixScroller, comixSlot, 2*time.Minute)
		if err == nil {
			err = EverySlotHasImage(p, comixSlot)
		}
		if err == nil || ctx.Err() != nil || try == tries {
			return nil, err
		}
		state, stateErr := browser.Eval[comixState](p, comixStateJS)
		if stateErr != nil {
			return nil, err
		}
		// With the window visible the user may have completed a check before
		// the scrolling ended, so one more pass is worth it.
		if !state.Check && (try > 1 || !comixVisible(p)) {
			return nil, err
		}
	}
}

// comixHelpersJS defines what the scripts below share: rowsKey identifies the
// chapters on show, activePage is the label of the current pager button, and
// checkShown reports whether Comix is showing its "Security check" dialog. The
// app only ever looks at that dialog; completing it is up to the user.
const comixHelpersJS = `
	const rowLinks = () => [...document.querySelectorAll('ul.mchap-list > li.mchap-item a.mchap-row__primary')]
	const rowsKey = () => rowLinks().map((a) => a.href).join(' ')
	const activeButton = () => document.querySelector('nav.npager button.npager__num.is-active, nav.npager [aria-current="page"]')
	const activePage = () => activeButton()?.textContent?.trim() || ''
	const visible = (el) => {
		const r = el.getBoundingClientRect()
		return r.width > 0 && r.height > 0 && el.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })
	}
	const checkShown = () => [...document.querySelectorAll('[role="dialog"], [role="alertdialog"], dialog[open]')].some((d) => {
		const labelledBy = (d.getAttribute('aria-labelledby') || '').split(/\s+/).filter(Boolean)
		const text = [
			d.getAttribute('aria-label'), d.title, d.textContent,
			...labelledBy.map((id) => document.getElementById(id)?.textContent),
			...[...d.querySelectorAll('[aria-label]')].map((el) => el.getAttribute('aria-label')),
		].join(' ')
		// A dialog kept in the page while closed does not count. An open one
		// can have no size of its own when its content is positioned.
		return /security\s+check/i.test(text) && !d.closest('[aria-hidden="true"]')
			&& [d, ...d.querySelectorAll('*')].some(visible)
	})
`

// comixState is what the waits look at.
type comixState struct {
	Rows   string `json:"rows"`
	Active string `json:"active"`
	Reader bool   `json:"reader"` // a reader page has its image
	Check  bool   `json:"check"`  // the security check is showing
}

const comixStateJS = `(() => {` + comixHelpersJS + `
	return {
		rows: rowsKey(),
		active: activePage(),
		reader: !!document.querySelector('` + comixSlot + ` img'),
		check: checkShown(),
	}
})()`

// comixWait polls the page until ready accepts its state, or returns
// errComixTimeout. If a security check comes up first, it returns
// errComixCheck, or, when the user can see the window, gives them time to
// complete the check and then starts the timeout again.
func comixWait(ctx context.Context, p *browser.Page, timeout time.Duration, ready func(comixState) bool) error {
	deadline := time.Now().Add(timeout)
	var checkDeadline, failingSince time.Time
	for {
		state, err := browser.Eval[comixState](p, comixStateJS)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		now := time.Now()
		switch {
		case err != nil:
			// Completing a check can reload the page, which fails a script
			// that runs at that moment.
			if checkDeadline.IsZero() {
				return err
			}
			if failingSince.IsZero() {
				failingSince = now
			}
			if now.Sub(failingSince) > comixReloadWait {
				return err
			}
		case ready(state):
			return nil
		case state.Check:
			if !comixVisible(p) {
				return errComixCheck
			}
			if checkDeadline.IsZero() {
				checkDeadline = now.Add(comixCheckWait)
			}
			if now.After(checkDeadline) {
				return errComixCheckTimeout
			}
			deadline = now.Add(timeout)
			failingSince = time.Time{}
		case now.After(deadline):
			return errComixTimeout
		default:
			failingSince = time.Time{}
		}
		if err := sleepWithContext(ctx, comixPollInterval); err != nil {
			return err
		}
	}
}

// ListSeries reads every page of a Comix series' chapter list. If Comix stops
// answering part way, it returns the chapters found so far with a Warning.
func (c Comix) ListSeries(ctx context.Context, p *browser.Page) (SeriesInfo, error) {
	err := comixWait(ctx, p, comixListWait, func(s comixState) bool { return s.Rows != "" })
	if errors.Is(err, errComixTimeout) {
		return SeriesInfo{}, fmt.Errorf("the chapter list did not appear within %s. Try again later, or tick \"Show browser window\" to see what Comix shows", comixListWait)
	}
	if err != nil {
		return SeriesInfo{}, err
	}

	info := SeriesInfo{Site: c.Name(), Chapters: []SeriesItem{}, Volumes: []SeriesItem{}}
	total, err := comixReadPages(ctx, p, &info)
	// Running out of time keeps what was found; cancelling does not.
	if errors.Is(ctx.Err(), context.Canceled) {
		return SeriesInfo{}, ctx.Err()
	}
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	if len(info.Chapters) == 0 {
		if err == nil {
			err = errors.New("found no chapters on the page")
		}
		return SeriesInfo{}, err
	}
	if err != nil {
		slog.Warn("comix chapter list is incomplete", "url", info.URL, "chapters", len(info.Chapters), "total", total, "err", err)
	}
	info.Warning = comixWarning(err, len(info.Chapters), total)
	SortSeriesItems(info.Chapters)
	return info, nil
}

type comixListPage struct {
	Title string            `json:"title"`
	URL   string            `json:"url"`
	Total int               `json:"total"`
	Key   string            `json:"key"`
	Rows  []comixChapterRow `json:"rows"`
}

type comixChapterRow struct {
	URL      string `json:"url"`
	Label    string `json:"label"`
	Title    string `json:"title"`
	Group    string `json:"group"`
	Uploader string `json:"uploader"`
	Official bool   `json:"official"`
}

const comixListPageJS = `(() => {` + comixHelpersJS + `
	const text = (el, sel) => el?.querySelector(sel)?.textContent?.trim() || ''
	const total = document.querySelector('.mchap-foot__hint')?.textContent?.match(/\bof\s+(\d[\d.,\s]*)/i)
	return {
		title: text(document, 'h1.mpage__title') || document.title || '',
		url: location.href,
		total: total ? Number(total[1].replace(/\D/g, '')) : 0,
		key: rowsKey(),
		rows: rowLinks().filter((a) => a.href).map((a) => {
			const item = a.closest('li.mchap-item')
			const group = item.querySelector('.mchap-row__group')
			const uploader = item.querySelector('.mchap-row__uploader')
			return {
				url: a.href,
				label: text(a, '.mchap-row__ch'),
				title: text(a, '.mchap-row__title'),
				group: text(group, 'span') || group?.textContent?.trim() || '',
				uploader: text(uploader, 'span') || uploader?.textContent?.trim()
					|| (uploader?.title || '').replace(/^uploaded by\s+/i, '').trim(),
				official: !!group && (group.matches('.is-official') || !!group.querySelector('.is-official')),
			}
		}),
	}
})()`

func (r comixChapterRow) item() SeriesItem {
	it := SeriesItem{
		Kind:   "chapter",
		Number: comixNumberRe.FindString(r.Label),
		Label:  r.Label,
		Title:  r.Title,
		Group:  r.Group,
		URL:    r.URL,
	}
	if it.Group == "" {
		it.Group = r.Uploader
	}
	switch {
	case r.Official:
		it.Type = TypeOfficial
	case it.Group != "":
		it.Type = TypeUnofficial
	}
	return it
}

// comixReadPages adds the chapters of every list page to info, reporting each
// page's new ones as it goes. It returns how many chapters Comix says there
// are, or 0 if it does not say. On an error info keeps what was found.
func comixReadPages(ctx context.Context, p *browser.Page, info *SeriesInfo) (total int, err error) {
	seen := make(map[string]bool)
	for pageNum := 1; ; pageNum++ {
		page, err := browser.Eval[comixListPage](p, comixListPageJS)
		if err != nil {
			return total, fmt.Errorf("read chapter page %d: %w", pageNum, err)
		}
		if page.Total > 0 {
			total = page.Total
		}
		update := SeriesUpdate{Total: total}
		if pageNum == 1 {
			info.Title, info.URL = page.Title, page.URL
			update.Title = page.Title
		}
		for _, row := range page.Rows {
			if !seen[row.URL] {
				seen[row.URL] = true
				update.Items = append(update.Items, row.item())
			}
		}
		info.Chapters = append(info.Chapters, update.Items...)
		if len(update.Items) > 0 {
			ReportSeries(ctx, update)
		}

		if total > 0 && len(info.Chapters) >= total {
			return total, nil
		}
		if pageNum >= comixMaxSeriesPages {
			return total, errComixTooLong
		}
		if err := sleepWithContext(ctx, comixPagePause); err != nil {
			return total, err
		}
		more, err := comixNextPage(ctx, p, pageNum+1, page.Key)
		if err != nil {
			return total, fmt.Errorf("wait for chapter page %d: %w", pageNum+1, err)
		}
		if !more {
			return total, nil
		}
	}
}

// comixNextPage moves the list to page target and waits for its rows to
// replace the ones identified by prevRows. It returns false if there is no
// further page.
func comixNextPage(ctx context.Context, p *browser.Page, target int, prevRows string) (bool, error) {
	shown := func(s comixState) bool {
		// The pager can move before the rows do, and a skipped page would go
		// unnoticed, so both have to match.
		_, notNumber := strconv.Atoi(s.Active)
		return s.Rows != "" && s.Rows != prevRows && (notNumber != nil || s.Active == strconv.Itoa(target))
	}

	// With a check on screen this waits for the user, or gives up at once.
	if err := comixWait(ctx, p, comixPageWait, func(s comixState) bool { return !s.Check }); err != nil {
		return false, err
	}
	res, err := comixClickPage(p, target, prevRows)
	if err != nil || res == comixNoNext {
		return false, err
	}
	err = comixWait(ctx, p, comixPageWait, shown)
	for _, wait := range comixRetryWaits {
		if !errors.Is(err, errComixTimeout) {
			break
		}
		// The page may still arrive while waiting to ask again.
		if err = comixWait(ctx, p, wait, shown); !errors.Is(err, errComixTimeout) {
			break
		}
		if _, err = comixClickPage(p, target, prevRows); err == nil {
			err = comixWait(ctx, p, comixPageWait, shown)
		}
	}
	return err == nil, err
}

// comixNoNext is comixClickPage's result on the last page.
const comixNoNext = "none"

// comixClickPage clicks the pager button for page target. The pager only
// shows the numbers around the current page, so it falls back to a "next"
// button, but never to another number, which would skip pages.
func comixClickPage(p *browser.Page, target int, prevRows string) (string, error) {
	return browser.Eval[string](p, fmt.Sprintf(`(() => {`+comixHelpersJS+`
		const target = %d
		// The page must not be used from under the dialog.
		if (checkShown()) return 'blocked'
		if (rowsKey() && rowsKey() !== %q) return 'moved'
		const label = (b) => [b.textContent, b.getAttribute('aria-label'), b.title].join(' ').trim()
		const enabled = [...document.querySelectorAll('nav.npager button')].filter(
			(b) => !b.disabled && b.getAttribute('aria-disabled') !== 'true' && !b.classList.contains('is-disabled')
		)
		let button = enabled.find((b) => (b.textContent || '').trim() === String(target))
		const active = activeButton()
		// "Next" is relative, so it only helps from the page before target.
		if (!button && active && (!/^\d+$/.test(activePage()) || activePage() === String(target - 1))) {
			button = enabled.find((b) =>
				active.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING
				&& !/\d|\.\.\.|…|»|\blast\b/i.test(label(b)))
		}
		// An empty list is not the end of the list; it failed to load.
		if (!button) return rowsKey() ? %q : 'empty'
		// Direct JS click avoids pointer simulation that can trigger ad popups.
		button.click()
		return 'clicked'
	})()`, target, prevRows, comixNoNext))
}

// comixWarning says why a list of count chapters is incomplete, or returns ""
// if it is not. Err is what stopped the paging, and total is 0 if unknown.
func comixWarning(err error, count, total int) string {
	loaded := fmt.Sprintf("(%s loaded)", comixThousands(count))
	if total > 0 {
		loaded = fmt.Sprintf("(%s of %s loaded)", comixThousands(count), comixThousands(total))
	}
	switch {
	case errors.Is(err, errComixTooLong), errors.Is(err, context.DeadlineExceeded):
		return "This series took too long to read, so this list is incomplete " + loaded + "."
	case errors.Is(err, errComixCheck):
		return "Comix is asking for a security check, so this list is incomplete " + loaded +
			`. Tick "Show browser window", try again, and complete the check in the window that opens.`
	case errors.Is(err, errComixCheckTimeout):
		return "The Comix security check was not completed in time, so this list is incomplete " + loaded + "."
	case err != nil:
		return "Comix stopped responding, so this list is incomplete " + loaded + "."
	case count < total:
		return "Comix showed fewer chapters than it says it has, so this list is incomplete " + loaded + "."
	}
	return ""
}

// comixThousands formats n with thousands separators, such as "4,884".
func comixThousands(n int) string {
	digits := []byte(strconv.Itoa(n))
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = slices.Insert(digits, i, ',')
	}
	return string(digits)
}
