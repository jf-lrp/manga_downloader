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

// mangafireListWait bounds how long one Eval waits in the page, so a cancelled
// listing stops soon.
const mangafireListWait = time.Second

// mangafireMaxPages guards against a pager that never ends. One Piece, one of
// the longest series, has 364 pages.
const mangafireMaxPages = 2000

// Variables so tests can shorten them.
var (
	// mangafirePageTimeout bounds the wait for one page of a list.
	mangafirePageTimeout = 10 * time.Second
	// mangafireRetryPause gives the site a moment before a failed page is
	// asked for again.
	mangafireRetryPause = time.Second
)

// errMangafireStalled means a list page, tab or filter did not load, even
// after a retry.
var errMangafireStalled = errors.New("mangafire stopped responding while listing the series")

const (
	mangafireLanguage = "Language"
	mangafireType     = "Chapter type"
)

// mangafireLang is a language as the app shows it.
type mangafireLang struct{ code, name string }

// mangafireLangs maps the site's flag icons to languages. The names are only
// used for flags missing from the page's own language list.
var mangafireLangs = map[string]mangafireLang{
	"gb": {"en", "English"},
	"us": {"en", "English"},
	"es": {"es", "Spanish"},
	"mx": {"es-la", "Spanish (LATAM)"},
	"ar": {"es-la", "Spanish (LATAM)"},
	"fr": {"fr", "French"},
	"jp": {"ja", "Japanese"},
	"br": {"pt-br", "Portuguese (Br)"},
	"pt": {"pt", "Portuguese"},
	"kr": {"ko", "Korean"},
	"cn": {"zh", "Chinese"},
	"tw": {"zh-hk", "Chinese (Traditional)"},
	"hk": {"zh-hk", "Chinese (Traditional)"},
	"de": {"de", "German"},
	"it": {"it", "Italian"},
	"ru": {"ru", "Russian"},
	"ua": {"uk", "Ukrainian"},
	"pl": {"pl", "Polish"},
	"cz": {"cs", "Czech"},
	"tr": {"tr", "Turkish"},
	"id": {"id", "Indonesian"},
	"my": {"ms", "Malay"},
	"ph": {"tl", "Filipino"},
	"vn": {"vi", "Vietnamese"},
	"th": {"th", "Thai"},
	"in": {"hi", "Hindi"},
	"sa": {"ar", "Arabic"},
	"ir": {"fa", "Persian"},
	"il": {"he", "Hebrew"},
	"nl": {"nl", "Dutch"},
	"hu": {"hu", "Hungarian"},
	"ro": {"ro", "Romanian"},
	"bg": {"bg", "Bulgarian"},
	"gr": {"el", "Greek"},
	"se": {"sv", "Swedish"},
	"dk": {"da", "Danish"},
}

type mangafireRawItem struct {
	URL   string `json:"url"`
	Label string `json:"label"`
	Title string `json:"title"`
	Flag  string `json:"flag"`
}

// mangafireList is one page of the chapter or volume list.
type mangafireList struct {
	// State is "ready", "empty", "loading", "failed" (the site gave up on the
	// request) or "missing" (the page has no such control).
	State string             `json:"state"`
	Items []mangafireRawItem `json:"items"`
	Page  int                `json:"page"`
	// LastPage is the highest page number shown, which is the real last page
	// only when HasNext is false.
	LastPage int  `json:"lastPage"`
	HasNext  bool `json:"hasNext"`
	// Language and Type are the chosen dropdown values, or "" without one.
	Language string `json:"language"`
	Type     string `json:"type"`
}

func (l mangafireList) more() bool { return l.HasNext || l.LastPage > l.Page }

// mangafireView says which list must be showing before its rows are read.
// Zero values accept anything.
type mangafireView struct {
	kind     string
	language string
	typ      string
	page     int
	notPage  int // any page but this one
}

type mangafireOption struct {
	Name string `json:"name"`
	Flag string `json:"flag"`
}

// mangafireAll returns the option that shows everything, such as "All
// languages", or "".
func mangafireAll(options []mangafireOption) string {
	for _, o := range options {
		if o.Flag == "" && strings.HasPrefix(o.Name, "All ") {
			return o.Name
		}
	}
	return ""
}

// mangafireLister collects the lists of one series page.
type mangafireLister struct {
	p     *browser.Page
	title string // sent with the first update
	langs map[string]string
	seen  map[string]bool
	// total is how many entries the site lists, as far as known.
	total    int
	chapters []SeriesItem
	volumes  []SeriesItem
}

// ListSeries discovers the series title, URL, chapters, and volumes on a
// Mangafire series page, in every language.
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

	meta, err := browser.Eval[mangafireMeta](p, `(() => ({
		title: (document.querySelector('h1.hero__title')?.textContent || '').trim() || document.title.trim(),
		url: location.href,
	}))()`)
	if err != nil {
		if ctx.Err() != nil {
			return SeriesInfo{}, ctx.Err()
		}
		return SeriesInfo{}, fmt.Errorf("read series metadata: %w", err)
	}

	l := &mangafireLister{
		p:     p,
		title: meta.Title,
		langs: make(map[string]string),
		seen:  make(map[string]bool),
	}
	err = l.listChapters(ctx)
	if err == nil {
		// Last, because the site forgets the volume filter on a tab change.
		err = l.listVolumes(ctx)
	}
	if ctx.Err() != nil {
		return SeriesInfo{}, ctx.Err()
	}
	if err != nil && len(l.chapters)+len(l.volumes) == 0 {
		return SeriesInfo{}, err
	}

	SortSeriesItems(l.chapters)
	SortSeriesItems(l.volumes)
	return SeriesInfo{
		Site:     "mangafire",
		Title:    meta.Title,
		URL:      meta.URL,
		Chapters: l.chapters,
		Volumes:  l.volumes,
		Warning:  mangafireWarning(err != nil, len(l.chapters)+len(l.volumes), l.total),
	}, nil
}

// mangafireWarning tells the user what is missing, or returns "" when the
// list is complete.
func mangafireWarning(stalled bool, found, total int) string {
	if !stalled && found >= total {
		return ""
	}
	loaded := mangafireThousands(found) + " loaded"
	if total > found {
		loaded = fmt.Sprintf("%s of about %s loaded", mangafireThousands(found), mangafireThousands(total))
	}
	reason := "MangaFire showed fewer entries than it counts"
	if stalled {
		reason = "MangaFire stopped responding"
	}
	return fmt.Sprintf("%s, so this list is incomplete (%s).", reason, loaded)
}

// mangafireThousands formats n as 7,266.
func mangafireThousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func (l *mangafireLister) listChapters(ctx context.Context) error {
	v, first, ok, err := l.openTab(ctx, "chapter")
	if err != nil || !ok {
		return err
	}
	v, first, langErr := l.showAllLanguages(ctx, v, first)
	if langErr != nil && !errors.Is(langErr, errMangafireStalled) {
		return langErr
	}
	types, err := l.options(ctx, mangafireType)
	if err != nil && !errors.Is(err, errMangafireStalled) {
		return err
	}
	all := mangafireAll(types)
	if all != "" && first.Type != all {
		if v, first, err = l.choose(ctx, v, mangafireType, all); err != nil {
			return err
		}
	}
	total, first, err := l.count(ctx, v, first)
	if err != nil {
		return err
	}
	l.total += total

	// The rows do not say whether they are official, only the filter does.
	filters := []struct{ option, typ string }{{"Official", TypeOfficial}, {"Unofficial", TypeUnofficial}}
	hasFilters := all != ""
	for _, f := range filters {
		hasFilters = hasFilters && slices.ContainsFunc(types, func(o mangafireOption) bool { return o.Name == f.option })
	}
	if !hasFilters {
		if err := l.readPages(ctx, v, "", first, 0); err != nil {
			return err
		}
		return langErr
	}
	for _, f := range filters {
		var list mangafireList
		v, list, err = l.choose(ctx, v, mangafireType, f.option)
		if errors.Is(err, errMangafireStalled) {
			break // the pass over all types below lists the rest
		}
		if err != nil {
			return err
		}
		if err := l.readPages(ctx, v, f.typ, list, 0); err != nil {
			return err
		}
	}
	if total > 0 && len(l.chapters) >= total {
		return langErr
	}
	if v, first, err = l.choose(ctx, v, mangafireType, all); err != nil {
		return err
	}
	if err := l.readPages(ctx, v, "", first, total); err != nil {
		return err
	}
	return langErr
}

func (l *mangafireLister) listVolumes(ctx context.Context) error {
	v, first, ok, err := l.openTab(ctx, "volume")
	if err != nil || !ok {
		return err
	}
	// The tab starts on one language, usually English.
	v, first, langErr := l.showAllLanguages(ctx, v, first)
	if langErr != nil && !errors.Is(langErr, errMangafireStalled) {
		return langErr
	}
	total, first, err := l.count(ctx, v, first)
	if err != nil {
		return err
	}
	l.total += total
	if err := l.readPages(ctx, v, "", first, 0); err != nil {
		return err
	}
	return langErr
}

// openTab shows the chapter or volume list. ok is false if the series has none.
func (l *mangafireLister) openTab(ctx context.Context, kind string) (v mangafireView, list mangafireList, ok bool, err error) {
	v = mangafireView{kind: kind}
	other := mangafireView{kind: "volume"}
	if kind == "volume" {
		other.kind = "chapter"
	}
	ok, err = browser.Eval[bool](l.p, fmt.Sprintf(`(() => {
		%s
		return Boolean(tab(%q) || root.querySelector(%q))
	})()`, mangafireHelpersJS, kind, mangafireRows(kind)))
	if err != nil || !ok {
		return v, list, false, err
	}
	list, err = l.turn(ctx, v, mangafireTabJS(kind), other, mangafireTabJS(other.kind))
	if err == nil {
		list, err = l.firstPage(ctx, v, list)
	}
	v.language, v.typ = list.Language, list.Type
	return v, list, true, err
}

// showAllLanguages switches the open list to every language and remembers the
// language names. If the switch fails it returns the list as it was, along
// with errMangafireStalled.
func (l *mangafireLister) showAllLanguages(ctx context.Context, v mangafireView, list mangafireList) (mangafireView, mangafireList, error) {
	options, err := l.options(ctx, mangafireLanguage)
	if errors.Is(err, errMangafireStalled) && strings.HasPrefix(list.Language, "All ") {
		return v, list, nil // only the language names are missing
	}
	if err != nil {
		return v, list, err
	}
	for _, o := range options {
		if o.Flag != "" {
			l.langs[o.Flag] = o.Name
		}
	}
	all := mangafireAll(options)
	if all == "" || all == list.Language {
		return v, list, nil
	}
	allView, allList, err := l.choose(ctx, v, mangafireLanguage, all)
	if err != nil {
		return v, list, err
	}
	return allView, allList, nil
}

// count works out how many entries the open list has from its last page, and
// returns to the first one. The total is 0 if the last page does not load.
func (l *mangafireLister) count(ctx context.Context, v mangafireView, first mangafireList) (int, mangafireList, error) {
	if !first.more() {
		return len(first.Items), first, nil
	}
	to, back := v, v
	to.notPage = first.Page
	back.page = first.Page
	total := 0
	last, err := l.turn(ctx, to, mangafireLastPageJS, back, mangafirePageJS(first.Page))
	if err == nil {
		total = (last.Page-1)*len(first.Items) + len(last.Items)
	} else if !errors.Is(err, errMangafireStalled) {
		return 0, first, err
	}
	first, err = l.do(ctx, back, mangafirePageJS(first.Page))
	return total, first, err
}

// readPages adds the entries of every page from list on, labelled typ. It
// stops early once it has found enough chapters, if enough is not 0.
func (l *mangafireLister) readPages(ctx context.Context, v mangafireView, typ string, list mangafireList, enough int) error {
	for {
		l.add(ctx, v.kind, typ, list.Items)
		if !list.more() || enough > 0 && len(l.chapters) >= enough {
			return nil
		}
		if list.Page >= mangafireMaxPages {
			return errMangafireStalled
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		to, back := v, v
		to.page = list.Page + 1
		back.page = list.Page
		next, err := l.turn(ctx, to, mangafirePageJS(to.page), back, mangafirePageJS(back.page))
		if err != nil {
			return err
		}
		list = next
	}
}

// add keeps the entries not seen before and reports them.
func (l *mangafireLister) add(ctx context.Context, kind, typ string, raw []mangafireRawItem) {
	var items []SeriesItem
	for _, r := range raw {
		if l.seen[r.URL] {
			continue
		}
		l.seen[r.URL] = true
		lang := l.lang(r.Flag)
		items = append(items, SeriesItem{
			Kind:     kind,
			Number:   mangafireNumRe.FindString(r.Label),
			Label:    r.Label,
			Title:    r.Title,
			Lang:     lang.code,
			Language: lang.name,
			Type:     typ,
			URL:      r.URL,
		})
	}
	if len(items) == 0 {
		return
	}
	if kind == "volume" {
		l.volumes = append(l.volumes, items...)
	} else {
		l.chapters = append(l.chapters, items...)
	}
	// The site may add entries, or never have shown its last page.
	total := max(l.total, len(l.chapters)+len(l.volumes))
	ReportSeries(ctx, SeriesUpdate{Title: l.title, Items: items, Total: total})
	l.title = ""
}

// lang returns the language of a flag icon, by its name on the page if known.
func (l *mangafireLister) lang(flag string) mangafireLang {
	if flag == "" {
		return mangafireLang{}
	}
	lang, ok := mangafireLangs[flag]
	if !ok {
		lang = mangafireLang{flag, strings.ToUpper(flag)}
	}
	if name := l.langs[flag]; name != "" {
		lang.name = name
	}
	return lang
}

// options lists what the dropdown called name offers, or nothing if the page
// has no such dropdown. It is errMangafireStalled if the menu does not open.
func (l *mangafireLister) options(ctx context.Context, name string) ([]mangafireOption, error) {
	options, err := browser.Eval[[]mangafireOption](l.p, fmt.Sprintf(`(async () => {
		%s
		const name = %q
		if (!dropdown(name)) return null
		const options = (await open(name)).map((o) => ({ name: optionName(o), flag: flag(o) }))
		if (listbox(name)) dropdown(name).click()
		return options
	})()`, mangafireHelpersJS, name))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("read the %s filter: %w", strings.ToLower(name), err)
	}
	if options != nil && len(options) == 0 {
		return nil, errMangafireStalled
	}
	return options, nil
}

// choose picks option in the dropdown called name and returns the first page
// of the new list. The view returned is the one showing, also after an error.
func (l *mangafireLister) choose(ctx context.Context, v mangafireView, name, option string) (mangafireView, mangafireList, error) {
	to, before := v, v.typ
	if name == mangafireLanguage {
		before = v.language
		to.language = option
	} else {
		to.typ = option
	}
	list, err := l.turn(ctx, to, mangafireChooseJS(name, option), v, mangafireChooseJS(name, before))
	if err != nil {
		return v, list, err
	}
	list, err = l.firstPage(ctx, to, list)
	return to, list, err
}

// firstPage goes back to page 1 if the site kept another page number.
func (l *mangafireLister) firstPage(ctx context.Context, v mangafireView, list mangafireList) (mangafireList, error) {
	if list.Page == 1 {
		return list, nil
	}
	to, back := v, v
	to.page = 1
	back.page = list.Page
	return l.turn(ctx, to, mangafirePageJS(1), back, mangafirePageJS(list.Page))
}

// turn runs action and returns the list it leads to, trying twice. The site
// ignores a second click on a page or filter that failed to load, so undo
// first returns to back.
func (l *mangafireLister) turn(ctx context.Context, to mangafireView, action string, back mangafireView, undo string) (mangafireList, error) {
	for try := 1; ; try++ {
		list, err := l.do(ctx, to, action)
		if !errors.Is(err, errMangafireStalled) {
			return list, err
		}
		if _, backErr := l.do(ctx, back, undo); backErr != nil {
			return list, backErr
		}
		if try == 2 {
			return list, err
		}
		if err := mangafireSleep(ctx, mangafireRetryPause); err != nil {
			return list, err
		}
	}
}

// do runs action and waits for the list v describes. The error is
// errMangafireStalled if it does not appear.
func (l *mangafireLister) do(ctx context.Context, v mangafireView, action string) (mangafireList, error) {
	deadline := time.Now().Add(mangafirePageTimeout)
	for {
		if err := ctx.Err(); err != nil {
			return mangafireList{}, err
		}
		wait := max(min(mangafireListWait, time.Until(deadline)), 0)
		list, err := browser.Eval[mangafireList](l.p, mangafireReadJS(v, action, wait))
		if err != nil {
			if ctx.Err() != nil {
				return mangafireList{}, ctx.Err()
			}
			return mangafireList{}, fmt.Errorf("read the %s list: %w", v.kind, err)
		}
		switch {
		case list.State == "ready" || list.State == "empty":
			return list, nil
		case list.State != "loading" || !time.Now().Before(deadline):
			return mangafireList{}, errMangafireStalled
		}
		action = "" // it has run
	}
}

func mangafireRows(kind string) string {
	if kind == "volume" {
		return "a.card.volume-card"
	}
	return "div.chapters__list > div.chapter"
}

// mangafireHelpersJS finds the controls around the lists.
const mangafireHelpersJS = `
	const root = document.querySelector('section.chapters') || document.body
	const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
	const tab = (kind) => [...root.querySelectorAll('.section-tabs button[role="tab"]')]
		.find((b) => b.textContent.trim().toLowerCase().startsWith(kind))
	const dropdown = (name) => [...root.querySelectorAll('button[aria-label]')]
		.find((b) => b.getAttribute('aria-label').startsWith(name + ': '))
	const chosen = (name) => (dropdown(name)?.getAttribute('aria-label') || '').slice(name.length + 2)
	const listbox = (name) => (dropdown(name)?.closest('.dropdown') || root).querySelector('[role="listbox"]')
	const flag = (el) => (el?.querySelector('img.flag')?.src || '').split('/').pop().split('.')[0].toLowerCase()
	const optionName = (o) => (o.querySelector('.dropdown__option-name') || o).textContent.trim()
	const open = async (name) => {
		if (!dropdown(name)) return []
		if (!listbox(name)) dropdown(name).click()
		for (let i = 0; i < 100; i++) {
			const options = [...(listbox(name)?.querySelectorAll('button[role="option"]') || [])]
			if (options.length) return options
			await sleep(20)
		}
		return []
	}
	const pager = () => root.querySelector('nav.pagination')
	const arrow = (label) => pager()?.querySelector('button[aria-label="' + label + '"]:not(:disabled)')
	const numbers = () => [...(pager()?.querySelectorAll('button.pagination__page') || [])]
		.filter((b) => /^\d+$/.test(b.textContent.trim()))
	const number = (b) => Number(b.textContent.trim())
	const current = () => numbers().find((b) => b.getAttribute('aria-current') === 'page')
`

// The functions below return the body of a page function that uses one
// control and returns false if it is not there.

func mangafireTabJS(kind string) string {
	return fmt.Sprintf(`
		const button = tab(%q)
		if (button && button.getAttribute('aria-selected') !== 'true') button.click()
		return Boolean(button || root.querySelector(%q))`, kind, mangafireRows(kind))
}

func mangafireChooseJS(name, option string) string {
	return fmt.Sprintf(`
		if (chosen(%q) === %q) return true
		const option = (await open(%q)).find((o) => optionName(o) === %q)
		if (!option) return false
		// The menu reacts to the press, not to a click.
		option.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, cancelable: true, button: 0 }))
		return true`, name, option, name, option)
}

// mangafirePageJS goes to page n, which must be the first page or next to the
// current one: the pager only shows five numbers.
func mangafirePageJS(n int) string {
	return fmt.Sprintf(`
		const n = %d
		if (n === 1 && !pager()) return true
		const active = current()
		const button = numbers().find((b) => number(b) === n)
			|| (n === 1 && arrow('First page'))
			|| (active && number(active) + 1 === n && arrow('Next page'))
		button?.click()
		return Boolean(button)`, n)
}

const mangafireLastPageJS = `
		const button = arrow('Last page') || numbers().at(-1)
		button?.click()
		return Boolean(button)`

// mangafireReadJS runs action and reads the list once it is the one v
// describes. The rows and the state are read in one go, because the site
// keeps showing the old rows, under the new filter, until the new ones arrive
// or for good if the request fails. Only a "--loading" class marks them.
func mangafireReadJS(v mangafireView, action string, wait time.Duration) string {
	return fmt.Sprintf(`(async () => {
		%s
		const action = async () => {%s
		}
		if (await action() === false) return { state: 'missing' }
		const want = { language: %q, type: %q, page: %d, notPage: %d }
		const volumes = %t
		const read = () => {
			const chapterList = root.querySelector('div.chapters__list')
			const grid = root.querySelector('.card-grid')
			const list = volumes ? grid : chapterList
			const rows = [...root.querySelectorAll(%q)]
			const active = current()
			const out = {
				state: 'loading',
				items: [],
				page: active ? number(active) : 1,
				lastPage: Math.max(1, ...numbers().map(number)),
				hasNext: Boolean(arrow('Next page')),
				language: chosen('Language'),
				type: chosen('Chapter type'),
			}
			if (volumes ? chapterList : root.querySelector('a.card.volume-card')) return out // the other tab
			if (root.querySelector('.card--placeholder, .chapters__language-placeholder')) return out
			if (list?.getAttribute('aria-busy') === 'true') return out
			if (list && [...list.classList].some((c) => c.endsWith('--loading'))) return { ...out, state: 'failed' }
			if (want.language && out.language !== want.language) return out
			if (want.type && out.type !== want.type) return out
			if (want.page && out.page !== want.page) return out
			if (want.notPage && out.page === want.notPage) return out
			if (!rows.length) return { ...out, state: 'empty' }
			// Without a flag on the row, the list holds the chosen language.
			const listFlag = flag(dropdown('Language'))
			out.items = rows.flatMap((row) => {
				const a = volumes ? row : row.querySelector('a.chapter__num')
				if (!a?.href) return []
				const label = a.querySelector(volumes ? '.card__title' : '.chapter__label')
				return [{
					url: a.href,
					label: (label || a).textContent.trim(),
					title: volumes ? '' : (row.querySelector('.chapter__name')?.textContent || '').trim(),
					flag: flag(row) || listFlag,
				}]
			})
			return { ...out, state: 'ready' }
		}
		const deadline = Date.now() + %d
		let last = '', since = 0
		while (true) {
			const list = read()
			if (list.state === 'ready') return list
			if (list.state !== last) {
				last = list.state
				since = Date.now()
			}
			// Either can show for a moment while the page changes.
			if (list.state !== 'loading' && Date.now() - since >= 400) return list
			if (Date.now() >= deadline) return { ...list, state: 'loading' }
			await sleep(25)
		}
	})()`, mangafireHelpersJS, action, v.language, v.typ, v.page, v.notPage, v.kind == "volume",
		mangafireRows(v.kind), wait.Milliseconds())
}

func mangafireSleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
