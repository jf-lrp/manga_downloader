package sites

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/browser"
)

func TestMangafireMatches(t *testing.T) {
	for _, u := range []string{
		"https://mangafire.to/title/82043-bouryoku-banzai/volume/287751",
		"https://mangafire.cc/title/x/chapter/1",
	} {
		if got := For(u).Name(); got != "mangafire" {
			t.Errorf("For(%q) = %s, want mangafire", u, got)
		}
	}
}

func TestMangafireIsSeriesURL(t *testing.T) {
	tests := []struct {
		url  string
		want bool
	}{
		{"https://mangafire.to/title/82043-bouryoku-banzai", true},
		{"https://mangafire.to/title/82043-bouryoku-banzai/", true},
		{"mangafire.to/manga/82043-bouryoku-banzai", true},
		{"https://www.mangafire.cc/MANGA/some-slug?tab=chapters", true},
		{"https://mangafire.to/title/82043-bouryoku-banzai/chapter/123", false},
		{"https://mangafire.to/title/82043-bouryoku-banzai/volume/287751", false},
		{"https://mangafire.to/title", false},
		{"https://mangafire.to/", false},
		{"https://example.com/title/82043-bouryoku-banzai", false},
		{"", false},
	}
	var m Mangafire
	for _, tt := range tests {
		if got := m.IsSeriesURL(tt.url); got != tt.want {
			t.Errorf("IsSeriesURL(%q) = %v, want %v", tt.url, got, tt.want)
		}
	}
}

func TestMissingPages(t *testing.T) {
	tests := []struct {
		numbers  []int
		expected int
		want     []string
	}{
		{[]int{1, 2, 3}, 0, nil},
		{[]int{1, 2, 4, 6}, 0, []string{"3", "5"}},
		{[]int{2, 3}, 0, []string{"1"}},
		{[]int{1, 2}, 4, []string{"3", "4"}},
		{[]int{1, 0, 3}, 0, nil},
	}
	for _, tt := range tests {
		if got := missingPages(tt.numbers, tt.expected); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("missingPages(%v, %d) = %q, want %q", tt.numbers, tt.expected, got, tt.want)
		}
	}
}

func TestMangafireLongStripVirtualized(t *testing.T) {
	if _, err := browser.Locate(); errors.Is(err, browser.ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	const totalPages = 8
	var slots strings.Builder
	for i := range totalPages {
		fmt.Fprintf(&slots, `<div class="reader-page" data-index="%d" style="height:900px"></div>`, i)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/strip", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<body><div class="reader-strip">%s</div><script>
			const io = new IntersectionObserver((entries) => {
				for (const e of entries) {
					const idx = Number(e.target.dataset.index)
					if (e.isIntersecting) {
						if (!e.target.querySelector('img')) {
							const im = document.createElement('img')
							im.alt = 'Page ' + (idx + 1)
							im.src = '/img/' + (idx + 1) + '.svg'
							e.target.append(im)
						}
					} else {
						e.target.innerHTML = ''
					}
				}
			})
			document.querySelectorAll('.reader-page').forEach((el) => io.observe(el))
		</script></body>`, slots.String())
	})
	mux.HandleFunc("/img/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="300" height="900"/>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	b, err := browser.Start(ctx, browser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	p, err := b.Open(ctx, srv.URL+"/strip")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	var updates []progressUpdate
	progCtx := WithProgress(ctx, func(done, total int) {
		updates = append(updates, progressUpdate{done, total})
	})
	urls, err := (Mangafire{}).LoadAll(progCtx, p)
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	if len(updates) != totalPages {
		t.Fatalf("got %d progress updates, want %d: %v", len(updates), totalPages, updates)
	}
	for i, u := range updates {
		want := progressUpdate{i + 1, totalPages}
		if u != want {
			t.Errorf("updates[%d] = %+v, want %+v", i, u, want)
		}
	}
	if last := updates[len(updates)-1]; last != (progressUpdate{totalPages, totalPages}) {
		t.Errorf("final progress = %+v, want (%d, %d)", last, totalPages, totalPages)
	}
	if len(urls) != totalPages {
		t.Fatalf("got %d urls, want %d: %v", len(urls), totalPages, urls)
	}
	imgs := p.Images()
	for i, u := range urls {
		wantSuffix := fmt.Sprintf("/img/%d.svg", i+1)
		if !strings.HasSuffix(u, wantSuffix) {
			t.Errorf("urls[%d] = %q, want suffix %q", i, u, wantSuffix)
		}
		if _, ok := imgs[u]; !ok {
			t.Errorf("page %d (%s) not captured by browser", i+1, u)
		}
	}
}

func TestMangafireSwiperAndCancel(t *testing.T) {
	if _, err := browser.Locate(); errors.Is(err, browser.ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	const totalPages = 5
	// Slides are rendered in reverse order (5..1) plus a trailing .reader__end
	// slide so sorting by alt page number and .reader__end handling are tested.
	var slides strings.Builder
	for i := totalPages; i >= 1; i-- {
		fmt.Fprintf(&slides, `<div class="reader-swiper__slide" data-page="%d"></div>`, i)
	}
	slides.WriteString(`<div class="reader-swiper__slide"><div class="reader__end">End</div></div>`)
	const totalSlides = totalPages + 1

	mux := http.NewServeMux()
	mux.HandleFunc("/swiper", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<body><div class="swiper">%s</div><script>
			const slides = [...document.querySelectorAll('.reader-swiper__slide')]
			const carousel = document.querySelector('.swiper')
			function showSlide(idx) {
				slides.forEach((s, i) => {
					if (s.querySelector('.reader__end')) return
					if (i === idx) {
						const p = s.dataset.page
						s.innerHTML = '<img alt="Page ' + p + '" src="/img/' + p + '.svg">'
					} else {
						s.innerHTML = ''
					}
				})
			}
			carousel.swiper = {
				activeIndex: 0,
				slideTo(idx) {
					this.activeIndex = idx
					showSlide(idx)
				},
			}
			showSlide(0)
		</script></body>`, slides.String())
	})
	mux.HandleFunc("/img/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="300" height="900"/>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	b, err := browser.Start(ctx, browser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	// Full swiper run: checks progress, slide-0 reset, and alt-number sorting.
	p, err := b.Open(ctx, srv.URL+"/swiper")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	var updates []progressUpdate
	urls, err := (Mangafire{}).LoadAll(WithProgress(ctx, func(done, total int) {
		updates = append(updates, progressUpdate{done, total})
	}), p)
	if err != nil {
		t.Fatalf("LoadAll (swiper): %v", err)
	}
	if len(updates) != totalSlides || updates[len(updates)-1] != (progressUpdate{totalSlides, totalSlides}) {
		t.Fatalf("progress updates = %v, want %d updates ending at (%d, %d)", updates, totalSlides, totalSlides, totalSlides)
	}
	activeIdx, err := browser.Eval[int](p, `document.querySelector('.swiper').swiper.activeIndex`)
	if err != nil || activeIdx != 0 {
		t.Errorf("activeIndex = %d (err=%v), want reset to 0", activeIdx, err)
	}
	if len(urls) != totalPages {
		t.Fatalf("got %d urls, want %d: %v", len(urls), totalPages, urls)
	}
	for i, u := range urls {
		wantSuffix := fmt.Sprintf("/img/%d.svg", i+1)
		if !strings.HasSuffix(u, wantSuffix) {
			t.Errorf("urls[%d] = %q, want suffix %q", i, u, wantSuffix)
		}
	}

	// Cancel between steps: stops promptly after 2 steps.
	p2, err := b.Open(ctx, srv.URL+"/swiper")
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()

	stepCtx, stepCancel := context.WithCancel(ctx)
	defer stepCancel()
	steps := 0
	_, err = (Mangafire{}).LoadAll(WithProgress(stepCtx, func(done, total int) {
		steps++
		if steps >= 2 {
			stepCancel()
		}
	}), p2)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if steps != 2 {
		t.Errorf("steps = %d, want 2", steps)
	}
}

func TestMangafireCurrentSwiperDOM(t *testing.T) {
	if _, err := browser.Locate(); errors.Is(err, browser.ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	// Slide 0: Page 1, Slide 1: double-page spread (Page 2 & Page 3),
	// Slide 2: Page 4, Slide 3: trailing .reader-swiper__end slide.
	const totalPages = 4
	const totalSlides = 4

	mux := http.NewServeMux()
	mux.HandleFunc("/swiper", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<body>
			<div class="swiper reader-swiper">
				<div class="swiper-wrapper">
					<div class="swiper-slide" data-pages="1"></div>
					<div class="swiper-slide" data-pages="2,3"></div>
					<div class="swiper-slide" data-pages="4"></div>
					<div class="swiper-slide reader-swiper__end">
						<div class="reader-ending"><section class="reader-end"><h2>End of Vol. 1</h2></section></div>
					</div>
				</div>
			</div>
			<script>
				const carousel = document.querySelector('.reader-swiper')
				const slides = [...carousel.querySelectorAll('.swiper-slide')]
				function showSlide(idx) {
					slides.forEach((s, i) => {
						if (s.matches('.reader-swiper__end')) return
						if (i === idx) {
							s.innerHTML = '<div class="swiper-zoom-container"><div class="reader-view">' +
								s.dataset.pages.split(',').map((p) =>
									'<div class="reader-page"><img class="reader-page__image" alt="Page ' + p + '" src="/img/' + p + '.svg"></div>'
								).join('') +
								'</div></div>'
						} else {
							s.innerHTML = ''
						}
					})
				}
				carousel.swiper = {
					activeIndex: 0,
					slideTo(idx) {
						this.activeIndex = idx
						showSlide(idx)
					},
				}
				showSlide(0)
			</script>
		</body>`)
	})
	mux.HandleFunc("/img/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="300" height="900"/>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	b, err := browser.Start(ctx, browser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	p, err := b.Open(ctx, srv.URL+"/swiper")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	var updates []progressUpdate
	urls, err := (Mangafire{}).LoadAll(WithProgress(ctx, func(done, total int) {
		updates = append(updates, progressUpdate{done, total})
	}), p)
	if err != nil {
		t.Fatalf("LoadAll (current swiper DOM): %v", err)
	}
	if len(updates) != totalSlides || updates[len(updates)-1] != (progressUpdate{totalSlides, totalSlides}) {
		t.Fatalf("progress updates = %v, want %d updates ending at (%d, %d)", updates, totalSlides, totalSlides, totalSlides)
	}
	if len(urls) != totalPages {
		t.Fatalf("got %d urls, want %d: %v", len(urls), totalPages, urls)
	}
	for i, u := range urls {
		wantSuffix := fmt.Sprintf("/img/%d.svg", i+1)
		if !strings.HasSuffix(u, wantSuffix) {
			t.Errorf("urls[%d] = %q, want suffix %q", i, u, wantSuffix)
		}
	}
}

func TestMangafireLive(t *testing.T) {
	pageURL := liveURL(t, "MANGA_LIVE_MANGAFIRE")
	urls, captured, _ := loadLive(t, pageURL)
	if len(urls) == 0 {
		t.Fatal("no page images found")
	}
	missing := 0
	for _, u := range urls {
		if _, ok := captured[u]; !ok {
			missing++
		}
	}
	t.Logf("%d pages, %d not captured by the browser", len(urls), missing)
	if missing > 0 {
		t.Errorf("%d of %d pages would need a second download", missing, len(urls))
	}
}

// TestMangafireListSeries uses a page without any filters.
func TestMangafireListSeries(t *testing.T) {
	if _, err := browser.Locate(); errors.Is(err, browser.ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/title/82043-bouryoku-banzai", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<body>
			<h1 class="hero__title">Bouryoku Banzai</h1>
			<section class="chapters">
				<div class="section-tabs">
					<button role="tab" aria-selected="true">Chapters</button>
					<button role="tab" aria-selected="false">Volumes</button>
				</div>
				<div class="chapters__panel"></div>
			</section>
			<script>
				const panel = document.querySelector('.chapters__panel')
				const tabs = [...document.querySelectorAll('.section-tabs button[role="tab"]')]

				function renderChapters(page) {
					const start = page === 1 ? 79 : 39
					const end = page === 1 ? 40 : 1
					let rows = ''
					for (let n = start; n >= end; n--) {
						rows += '<div class="chapter">' +
							'<a class="chapter__num" href="/title/82043-bouryoku-banzai/chapter/' + n + '">' +
							'<span class="chapter__label">Ch. ' + n + '</span></a>' +
							'<span class="chapter__name">Episode ' + n + '</span>' +
							'</div>'
					}
					panel.innerHTML = '<div class="chapters__list">' + rows + '</div>' +
						'<nav class="pagination">' +
						'<button class="pagination__page' + (page === 1 ? ' active' : '') + '"' + (page === 1 ? ' aria-current="page"' : '') + '>1</button>' +
						'<button class="pagination__page' + (page === 2 ? ' active' : '') + '"' + (page === 2 ? ' aria-current="page"' : '') + '>2</button>' +
						'</nav>'
					panel.querySelectorAll('.pagination__page').forEach((btn) => {
						btn.addEventListener('click', () => renderChapters(Number(btn.textContent.trim())))
					})
				}

				function renderVolumes() {
					panel.innerHTML = '<div class="card-grid">' +
						'<a class="card volume-card" href="/title/82043-bouryoku-banzai/volume/2"><div class="card__title">Volume 2</div></a>' +
						'<a class="card volume-card" href="/title/82043-bouryoku-banzai/volume/1"><div class="card__title">Volume 1</div></a>' +
						'</div>'
				}

				tabs[0].addEventListener('click', () => {
					tabs[0].setAttribute('aria-selected', 'true')
					tabs[1].setAttribute('aria-selected', 'false')
					renderChapters(1)
				})
				tabs[1].addEventListener('click', () => {
					tabs[0].setAttribute('aria-selected', 'false')
					tabs[1].setAttribute('aria-selected', 'true')
					renderVolumes()
				})

				renderChapters(1)
			</script>
		</body>`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	b, err := browser.Start(ctx, browser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	seriesURL := srv.URL + "/title/82043-bouryoku-banzai"
	p, err := b.Open(ctx, seriesURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	info, err := (Mangafire{}).ListSeries(ctx, p)
	if err != nil {
		t.Fatalf("ListSeries: %v", err)
	}
	if info.Site != "mangafire" {
		t.Errorf("Site = %q, want mangafire", info.Site)
	}
	if info.Title != "Bouryoku Banzai" {
		t.Errorf("Title = %q, want Bouryoku Banzai", info.Title)
	}
	if info.URL != seriesURL {
		t.Errorf("URL = %q, want %q", info.URL, seriesURL)
	}
	if info.Warning != "" {
		t.Errorf("Warning = %q, want none", info.Warning)
	}
	if len(info.Chapters) != 79 {
		t.Fatalf("got %d chapters, want 79", len(info.Chapters))
	}
	for i, ch := range info.Chapters {
		wantNum := fmt.Sprint(i + 1)
		wantLabel := "Ch. " + wantNum
		wantTitle := "Episode " + wantNum
		wantURL := fmt.Sprintf("%s/title/82043-bouryoku-banzai/chapter/%s", srv.URL, wantNum)
		if ch.Kind != "chapter" || ch.Number != wantNum || ch.Label != wantLabel || ch.Title != wantTitle || ch.URL != wantURL || ch.Lang != "" || ch.Type != "" {
			t.Fatalf("Chapters[%d] = %+v, want kind=chapter number=%q label=%q title=%q url=%q",
				i, ch, wantNum, wantLabel, wantTitle, wantURL)
		}
	}
	if len(info.Volumes) != 2 {
		t.Fatalf("got %d volumes, want 2: %+v", len(info.Volumes), info.Volumes)
	}
	for i, vol := range info.Volumes {
		wantNum := fmt.Sprint(i + 1)
		wantLabel := "Volume " + wantNum
		wantURL := fmt.Sprintf("%s/title/82043-bouryoku-banzai/volume/%s", srv.URL, wantNum)
		if vol.Kind != "volume" || vol.Number != wantNum || vol.Label != wantLabel || vol.URL != wantURL {
			t.Fatalf("Volumes[%d] = %+v, want kind=volume number=%q label=%q url=%q",
				i, vol, wantNum, wantLabel, wantURL)
		}
	}
}

// fakeEntry is one chapter or volume on the fake series page.
type fakeEntry struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Name     string `json:"name"`
	Flag     string `json:"flag"`
	Official bool   `json:"official"`
}

// fakeSeries configures the fake series page.
type fakeSeries struct {
	Chapters []fakeEntry `json:"chapters"`
	Volumes  []fakeEntry `json:"volumes"`
	// Fail maps a request, "tab|language|type|page", to how many times it
	// fails, and Hang lists requests that are never answered.
	Fail map[string]int `json:"fail"`
	Hang []string       `json:"hang"`
	// KeepPage keeps the page number when a filter changes.
	KeepPage bool `json:"keepPage"`
	// Missing lists entries that are counted but never shown.
	Missing []string `json:"missing"`
}

// fakeSeriesPage behaves like the live page: a filter shows its new label at
// once but the old rows until the new ones arrive, a failed request leaves
// them there with only a "--loading" class, asking again for what is already
// selected does nothing, and pages seen before appear without loading.
const fakeSeriesPage = `<body>
<h1 class="hero__title">Fake Series</h1>
<section class="chapters">
	<div class="section-tabs" role="tablist"></div>
	<div class="chapters__panel"></div>
</section>
<script>
const cfg = %s
const names = { gb: 'English', es: 'Spanish', mx: 'Spanish (LATAM)', br: 'Portuguese (Br)', xx: 'Klingon' }
const perPage = { chapters: 3, volumes: 2 }
const img = (f) => '<img class="flag" src="/w40/' + f + '.png">'
const panel = document.querySelector('.chapters__panel')
const tabs = document.querySelector('.section-tabs')
const cache = {}
const state = {
	chapters: { language: 'All languages', type: 'All types', page: 1 },
	volumes: { language: 'English', type: '', page: 1 },
}
const shown = {}
let tab = 'chapters', menu = '', busy = false, stale = false
const key = () => [tab, state[tab].language, state[tab].type, state[tab].page].join('|')

function load() {
	const s = state[tab], size = perPage[tab]
	let rows = cfg[tab] || []
	if (s.language !== 'All languages') rows = rows.filter((r) => names[r.flag] === s.language)
	if (s.type === 'Official') rows = rows.filter((r) => r.official)
	if (s.type === 'Unofficial') rows = rows.filter((r) => !r.official)
	const last = Math.max(1, Math.ceil(rows.length / size))
	const page = Math.min(s.page, last)
	rows = rows.slice((page - 1) * size, page * size).filter((r) => !(cfg.missing || []).includes(r.id))
	return { rows, page, last }
}

function request() {
	const k = key()
	if (cache[k]) {
		shown[tab] = cache[k]
		busy = stale = false
		return render()
	}
	busy = stale = true
	render()
	if ((cfg.hang || []).includes(k)) return
	setTimeout(() => {
		if (key() !== k) return
		busy = false
		if (cfg.fail?.[k] > 0) {
			cfg.fail[k]--
			return render()
		}
		shown[tab] = cache[k] = load()
		stale = false
		render()
	}, 4)
}

function set(change) {
	const before = key()
	Object.assign(state[tab], change)
	if (key() !== before) request()
	else render()
}

function dropdown(name, value, options) {
	const flag = Object.keys(names).find((f) => names[f] === value)
	const box = document.createElement('div')
	box.className = 'dropdown'
	box.innerHTML = '<button aria-label="' + name + ': ' + value + '">' + (flag ? img(flag) : '') +
		'<span class="dropdown__value">' + value + '</span></button>'
	box.firstChild.onclick = () => setTimeout(() => { menu = menu === name ? '' : name; render() }, 2)
	if (menu === name) {
		const list = document.createElement('div')
		list.setAttribute('role', 'listbox')
		for (const o of options) {
			const b = document.createElement('button')
			b.setAttribute('role', 'option')
			b.innerHTML = (o.flag ? img(o.flag) : '') + '<span class="dropdown__option-name">' + o.name + '</span>'
			b.onmousedown = () => {
				menu = ''
				const change = { [name === 'Language' ? 'language' : 'type']: o.name }
				if (!cfg.keepPage) change.page = 1
				set(change)
			}
			list.append(b)
		}
		box.append(list)
	}
	return box
}

function pager({ page, last }) {
	const nav = document.createElement('nav')
	nav.className = 'pagination'
	const button = (text, label, to) => {
		const b = document.createElement('button')
		if (label) b.setAttribute('aria-label', label)
		else b.className = 'pagination__page'
		b.textContent = text
		if (!label && to === page) b.setAttribute('aria-current', 'page')
		b.onclick = () => set({ page: to })
		nav.append(b)
	}
	const start = Math.max(1, Math.min(page - 2, last - 4))
	if (last > 5 && page > 1) { button('', 'First page', 1); button('', 'Previous page', page - 1) }
	for (let n = start; n <= Math.min(last, start + 4); n++) button(String(n), '', n)
	if (last > 5 && page < last) { button('', 'Next page', page + 1); button('', 'Last page', last) }
	return nav
}

function render() {
	tabs.innerHTML = ''
	for (const t of ['chapters', 'volumes']) {
		if (!cfg[t]?.length) continue
		const b = document.createElement('button')
		b.setAttribute('role', 'tab')
		b.setAttribute('aria-selected', String(t === tab))
		b.textContent = t[0].toUpperCase() + t.slice(1)
		b.onclick = () => {
			if (t === tab) return
			tab = t
			state.volumes = { language: 'English', type: '', page: 1 }
			shown.volumes = null
			request()
		}
		tabs.append(b)
	}
	panel.innerHTML = ''
	const data = shown[tab]
	if (!data) {
		panel.innerHTML = tab === 'chapters' ? '' : '<div class="chapters__toolbar"><span class="chapters__language-placeholder"></span></div>' +
			'<div class="card-grid"><div class="card card--placeholder"></div></div>'
		return
	}
	const s = state[tab]
	const bar = document.createElement('div')
	bar.className = 'chapters__toolbar'
	const flags = [...new Set(cfg[tab].map((r) => r.flag))]
	bar.append(dropdown('Language', s.language, [{ name: 'All languages' }, ...flags.map((f) => ({ name: names[f], flag: f }))]))
	if (s.type) bar.append(dropdown('Chapter type', s.type, ['All types', 'Official', 'Unofficial'].map((name) => ({ name }))))
	const list = document.createElement('div')
	list.className = tab === 'chapters' ? 'chapters__list' : 'card-grid'
	if (stale) list.classList.add(list.className + '--loading')
	list.setAttribute('aria-busy', String(busy))
	list.innerHTML = data.rows.map((r) => tab === 'chapters'
		? '<div class="chapter"><a class="chapter__num" href="/title/x/chapter/' + r.id + '">' + img(r.flag) +
			'<span class="chapter__label">' + r.label + '</span><span class="chapter__name">' + r.name + '</span></a></div>'
		: '<a class="card volume-card" href="/title/x/volume/' + r.id + '">' +
			(s.language === 'All languages' ? '<span class="volume-card__language">' + img(r.flag) + '</span>' : '') +
			'<div class="card__title">' + r.label + '</div></a>').join('') || '<div class="chapters__empty">No chapters match.</div>'
	panel.append(bar, list)
	if (data.last > 1) panel.append(pager(data))
}
tab = cfg.chapters?.length ? 'chapters' : 'volumes'
request()
</script></body>`

// fakeChapters returns n chapters that rotate through flags. Every third one
// is official.
func fakeChapters(n int, flags ...string) []fakeEntry {
	var out []fakeEntry
	for i := n; i >= 1; i-- {
		out = append(out, fakeEntry{
			ID:       fmt.Sprintf("c%d", i),
			Label:    fmt.Sprintf("Ch. %d", i),
			Name:     fmt.Sprintf("Episode %d", i),
			Flag:     flags[i%len(flags)],
			Official: i%3 == 0,
		})
	}
	return out
}

func fakeVolumes(n int, flags ...string) []fakeEntry {
	var out []fakeEntry
	for i := n; i >= 1; i-- {
		out = append(out, fakeEntry{ID: fmt.Sprintf("v%d", i), Label: fmt.Sprintf("Volume %d", i), Flag: flags[i%len(flags)]})
	}
	return out
}

func TestMangafireListSeriesVersions(t *testing.T) {
	if _, err := browser.Locate(); errors.Is(err, browser.ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	timeout, pause := mangafirePageTimeout, mangafireRetryPause
	mangafirePageTimeout, mangafireRetryPause = 1500*time.Millisecond, 10*time.Millisecond
	defer func() { mangafirePageTimeout, mangafireRetryPause = timeout, pause }()

	const all = "chapters|All languages|All types|"
	const official = "chapters|All languages|Official|"
	const unofficial = "chapters|All languages|Unofficial|"
	unofficialOnly := fakeChapters(8, "gb")
	for i := range unofficialOnly {
		unofficialOnly[i].Official = false
	}
	repeated := fakeVolumes(6, "gb", "es")
	repeated[3] = repeated[2]
	tests := []struct {
		name   string
		series fakeSeries
		// chapters and volumes are how many are found, all by default.
		chapters, volumes int
		// untyped means every chapter has an unknown type.
		untyped bool
		warning string
	}{
		{name: "over 100 pages", series: fakeSeries{Chapters: fakeChapters(320, "gb", "es", "mx", "br", "xx"), Volumes: fakeVolumes(23, "br", "es", "gb")}},
		{name: "one page", series: fakeSeries{Chapters: fakeChapters(3, "gb")}},
		{name: "volumes only", series: fakeSeries{Volumes: fakeVolumes(5, "gb", "es")}},
		{name: "nothing official", series: fakeSeries{Chapters: unofficialOnly, Volumes: fakeVolumes(1, "gb")}},
		{name: "page kept across filters", series: fakeSeries{Chapters: fakeChapters(40, "gb", "es"), Volumes: fakeVolumes(9, "gb", "es"), KeepPage: true}},
		{
			name: "every kind of request fails once",
			series: fakeSeries{
				Chapters: fakeChapters(40, "gb", "es"),
				Volumes:  fakeVolumes(9, "gb", "es"),
				Fail: map[string]int{
					all + "14": 1, official + "1": 1, official + "3": 1, unofficial + "1": 1, unofficial + "9": 1,
					"volumes|English||1": 1, "volumes|All languages||1": 1, "volumes|All languages||2": 1,
				},
			},
		},
		{
			// The old rows stay under the "Official" label, and must not be
			// taken for official ones.
			name:    "type filter never loads",
			series:  fakeSeries{Chapters: fakeChapters(20, "gb", "es"), Fail: map[string]int{official + "1": 9}},
			untyped: true,
		},
		{
			name:   "last page never loads",
			series: fakeSeries{Chapters: fakeChapters(22, "gb"), Fail: map[string]int{all + "8": 2}},
		},
		{
			name:     "paging fails",
			series:   fakeSeries{Chapters: fakeChapters(40, "gb"), Fail: map[string]int{unofficial + "4": 9}},
			chapters: 13 + 9,
			warning:  "MangaFire stopped responding, so this list is incomplete (22 of about 40 loaded).",
		},
		{
			name:     "paging hangs",
			series:   fakeSeries{Chapters: fakeChapters(40, "gb"), Hang: []string{official + "2"}},
			chapters: 3,
			warning:  "MangaFire stopped responding, so this list is incomplete (3 of about 40 loaded).",
		},
		{
			name: "volumes in other languages fail",
			series: fakeSeries{Chapters: fakeChapters(6, "gb"), Volumes: fakeVolumes(6, "gb", "es"),
				Fail: map[string]int{"volumes|All languages||1": 9}},
			volumes: 3,
			warning: "MangaFire stopped responding, so this list is incomplete (9 loaded).",
		},
		{
			// A repeat may have pushed another entry off its page.
			name:    "a volume shows twice",
			series:  fakeSeries{Chapters: fakeChapters(3, "gb"), Volumes: repeated},
			volumes: 5,
			warning: "MangaFire showed fewer entries than it counts, so this list is incomplete (8 of about 9 loaded).",
		},
		{
			name:     "a page misses a row",
			series:   fakeSeries{Chapters: fakeChapters(20, "gb"), Missing: []string{"c10"}},
			chapters: 19,
			warning:  "MangaFire showed fewer entries than it counts, so this list is incomplete (19 of about 20 loaded).",
		},
	}

	mux := http.NewServeMux()
	for i, tt := range tests {
		cfg, err := json.Marshal(tt.series)
		if err != nil {
			t.Fatal(err)
		}
		mux.HandleFunc(fmt.Sprintf("/title/%d", i), func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, fakeSeriesPage, cfg)
		})
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	b, err := browser.Start(ctx, browser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	langs := map[string]mangafireLang{
		"gb": {"en", "English"}, "es": {"es", "Spanish"}, "mx": {"es-la", "Spanish (LATAM)"},
		"br": {"pt-br", "Portuguese (Br)"}, "xx": {"xx", "Klingon"},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := b.Open(ctx, fmt.Sprintf("%s/title/%d", srv.URL, i))
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			var updates []SeriesUpdate
			info, err := (Mangafire{}).ListSeries(WithSeriesUpdates(ctx, func(u SeriesUpdate) {
				updates = append(updates, u)
			}), p)
			if err != nil {
				t.Fatalf("ListSeries: %v", err)
			}
			if info.Warning != tt.warning {
				t.Errorf("Warning = %q, want %q", info.Warning, tt.warning)
			}
			wantChapters := cmp.Or(tt.chapters, len(tt.series.Chapters))
			wantVolumes := cmp.Or(tt.volumes, len(tt.series.Volumes))
			if len(info.Chapters) != wantChapters || len(info.Volumes) != wantVolumes {
				t.Errorf("got %d chapters and %d volumes, want %d and %d",
					len(info.Chapters), len(info.Volumes), wantChapters, wantVolumes)
			}

			entries := make(map[string]fakeEntry)
			for _, e := range append(slices.Clone(tt.series.Chapters), tt.series.Volumes...) {
				entries[e.ID] = e
			}
			listed := make(map[string]SeriesItem)
			for _, it := range append(slices.Clone(info.Chapters), info.Volumes...) {
				e := entries[it.URL[strings.LastIndex(it.URL, "/")+1:]]
				want := SeriesItem{
					Kind: "volume", Number: mangafireNumRe.FindString(e.Label), Label: e.Label, Title: e.Name,
					Lang: langs[e.Flag].code, Language: langs[e.Flag].name, URL: it.URL,
				}
				if strings.HasPrefix(e.ID, "c") {
					want.Kind = "chapter"
					want.Type = TypeUnofficial
					if e.Official {
						want.Type = TypeOfficial
					}
					if tt.untyped {
						want.Type = ""
					}
				}
				if it != want {
					t.Fatalf("got %+v, want %+v", it, want)
				}
				listed[it.URL] = it
			}

			reported := 0
			for i, u := range updates {
				if (u.Title == "Fake Series") != (i == 0) {
					t.Errorf("updates[%d].Title = %q", i, u.Title)
				}
				for _, it := range u.Items {
					reported++
					if listed[it.URL] != it {
						t.Fatalf("reported %+v, listed %+v", it, listed[it.URL])
					}
				}
			}
			if reported != len(info.Chapters)+len(info.Volumes) {
				t.Errorf("updates held %d items, want %d", reported, len(info.Chapters)+len(info.Volumes))
			}
			if total := updates[len(updates)-1].Total; tt.warning == "" && total != reported {
				t.Errorf("last Total = %d, want %d", total, reported)
			}
		})
	}

	t.Run("cancel", func(t *testing.T) {
		p, err := b.Open(ctx, srv.URL+"/title/0")
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		listCtx, stop := context.WithCancel(ctx)
		defer stop()
		updates := 0
		_, err = (Mangafire{}).ListSeries(WithSeriesUpdates(listCtx, func(SeriesUpdate) {
			if updates++; updates == 3 {
				stop()
			}
		}), p)
		if !errors.Is(err, context.Canceled) || updates != 3 {
			t.Errorf("err = %v after %d updates, want context.Canceled after 3", err, updates)
		}
	})
}

func TestMangafireWarning(t *testing.T) {
	tests := []struct {
		stalled      bool
		found, total int
		want         string
	}{
		{false, 10, 10, ""},
		{false, 11, 10, ""},
		{true, 640, 7266, "MangaFire stopped responding, so this list is incomplete (640 of about 7,266 loaded)."},
		{true, 1234567, 0, "MangaFire stopped responding, so this list is incomplete (1,234,567 loaded)."},
	}
	for _, tt := range tests {
		if got := mangafireWarning(tt.stalled, tt.found, tt.total); got != tt.want {
			t.Errorf("mangafireWarning(%v, %d, %d) = %q, want %q", tt.stalled, tt.found, tt.total, got, tt.want)
		}
	}
}

func TestMangafireSeriesLive(t *testing.T) {
	seriesURL := liveURL(t, "MANGA_LIVE_MANGAFIRE_SERIES")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	b, err := browser.Start(ctx, browser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	p, err := b.Open(ctx, seriesURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	reported, total := 0, 0
	start := time.Now()
	info, err := (Mangafire{}).ListSeries(WithSeriesUpdates(ctx, func(u SeriesUpdate) {
		reported += len(u.Items)
		total = u.Total
	}), p)
	if err != nil {
		t.Fatalf("ListSeries: %v (after %d of %d items)", err, reported, total)
	}
	t.Logf("title=%q chapters=%d volumes=%d reported=%d total=%d warning=%q in %s", info.Title,
		len(info.Chapters), len(info.Volumes), reported, total, info.Warning, time.Since(start).Round(time.Second))
	counts := make(map[string]int)
	for _, it := range append(slices.Clone(info.Chapters), info.Volumes...) {
		counts[fmt.Sprintf("%s lang=%s (%s) type=%q", it.Kind, it.Lang, it.Language, it.Type)]++
	}
	for _, k := range slices.Sorted(maps.Keys(counts)) {
		t.Logf("%5d %s", counts[k], k)
	}
	if len(info.Chapters) == 0 {
		t.Error("expected at least 1 chapter")
	}
}
