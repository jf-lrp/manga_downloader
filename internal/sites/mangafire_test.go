package sites

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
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
	if len(info.Chapters) != 79 {
		t.Fatalf("got %d chapters, want 79", len(info.Chapters))
	}
	for i, ch := range info.Chapters {
		wantNum := fmt.Sprint(i + 1)
		wantLabel := "Ch. " + wantNum
		wantTitle := "Episode " + wantNum
		wantURL := fmt.Sprintf("%s/title/82043-bouryoku-banzai/chapter/%s", srv.URL, wantNum)
		if ch.Kind != "chapter" || ch.Number != wantNum || ch.Label != wantLabel || ch.Title != wantTitle || ch.URL != wantURL {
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

func TestMangafireSeriesLive(t *testing.T) {
	seriesURL := liveURL(t, "MANGA_LIVE_MANGAFIRE_SERIES")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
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

	info, err := (Mangafire{}).ListSeries(ctx, p)
	if err != nil {
		t.Fatalf("ListSeries: %v", err)
	}
	if len(info.Chapters) == 0 {
		t.Fatal("expected at least 1 chapter")
	}
	t.Logf("title=%q chapters=%d volumes=%d", info.Title, len(info.Chapters), len(info.Volumes))
}
