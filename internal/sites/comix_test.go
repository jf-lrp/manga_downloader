package sites

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/browser"
	"github.com/jf-lrp/manga_downloader/internal/extract"
)

func TestComixMatches(t *testing.T) {
	for _, u := range []string{
		"https://comix.to/title/2rj2-bouryoku-banzai/2596944-chapter-1",
		"https://www.comix.cc/title/x/1-chapter-1",
	} {
		if got := For(u).Name(); got != "comix" {
			t.Errorf("For(%q) = %s, want comix", u, got)
		}
	}
}

// liveURL returns the address in env, or skips the test. Live tests reach the
// real site, so they only run when asked for, e.g.
// MANGA_LIVE_COMIX=https://comix.to/title/... go test ./internal/sites/
func liveURL(t *testing.T, env string) string {
	t.Helper()
	u := os.Getenv(env)
	if u == "" {
		t.Skipf("set %s to a chapter URL to test against the live site", env)
	}
	return u
}

// loadLive opens pageURL with its adapter and returns the page images (as
// Source would find them), what the browser captured, and how many elements
// match the adapter's Container.
func loadLive(t *testing.T, pageURL string) ([]string, map[string]browser.Captured, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	b, err := browser.Start(ctx, browser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	p, err := b.Open(ctx, pageURL)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	adapter := For(pageURL)
	collected, err := adapter.LoadAll(ctx, p)
	if err != nil {
		t.Fatalf("LoadAll: %v", err)
	}
	slots, err := browser.Eval[int](p, fmt.Sprintf(`document.querySelectorAll(%q).length`, adapter.Container()))
	if err != nil {
		t.Fatal(err)
	}
	if collected != nil {
		return extract.OrderedUnique(collected), p.Images(), slots
	}
	html, err := p.HTML()
	if err != nil {
		t.Fatal(err)
	}
	final, err := p.URL()
	if err != nil {
		t.Fatal(err)
	}
	urls, err := extract.Images(strings.NewReader(html), final, extract.Options{Scope: adapter.Container()})
	if err != nil {
		t.Fatal(err)
	}
	return urls, p.Images(), slots
}

func TestComixSeriesLive(t *testing.T) {
	seriesURL := liveURL(t, "MANGA_LIVE_COMIX_SERIES")
	if !(Comix{}).IsSeriesURL(seriesURL) {
		t.Fatalf("IsSeriesURL(%q) = false, want true", seriesURL)
	}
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

	info, err := (Comix{}).ListSeries(ctx, p)
	if err != nil {
		t.Fatalf("ListSeries: %v", err)
	}
	if len(info.Chapters) == 0 {
		t.Fatal("expected at least 1 chapter, got 0")
	}
	t.Logf("title=%q chapters=%d", info.Title, len(info.Chapters))
}

func TestComixIsSeriesURL(t *testing.T) {
	c := Comix{}
	tests := []struct {
		url  string
		want bool
	}{
		{"https://comix.to/title/2rj2-bouryoku-banzai", true},
		{"comix.to/title/2rj2-bouryoku-banzai", true},
		{"https://www.comix.cc/Title/x/", true},
		{"https://comix.to/title/2rj2-bouryoku-banzai?tab=chapters", true},
		{"https://comix.to/title/2rj2-bouryoku-banzai/11896910-chapter-79", false},
		{"https://comix.to/title", false},
		{"https://comix.to/", false},
		{"https://example.com/title/foo", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := c.IsSeriesURL(tt.url); got != tt.want {
			t.Errorf("IsSeriesURL(%q) = %v, want %v", tt.url, got, tt.want)
		}
	}
}

func TestComixListSeries(t *testing.T) {
	if _, err := browser.Locate(); errors.Is(err, browser.ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/title/test-series", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html>
<html>
<head><title>Fallback Title</title></head>
<body>
	<h1 class="mpage__title">Bouryoku Banzai</h1>
	<div class="mpage__chapters">
		<ul class="mchap-list"></ul>
		<nav class="npager">
			<button class="npager__num is-active" data-page="1">1</button>
			<button class="npager__num" data-page="2">2</button>
		</nav>
	</div>
	<script>
		const pages = {
			1: [
				{ href: '/title/test-series/100-ch-10', ch: 'Ch. 10', title: 'Finale', group: '<span>Alpha Scans</span>' },
				{ href: '/title/test-series/95-ch-9-5', ch: 'Ch. 9.5', title: '', group: '' },
			],
			2: [
				{ href: '/title/test-series/95-ch-9-5', ch: 'Ch. 9.5', title: '', group: '' },
				{ href: '/title/test-series/20-ch-2', ch: 'Ch. 2', title: 'Second', group: 'Beta Group' },
				{ href: '/title/test-series/10-ch-1', ch: 'Ch. 1', title: 'First', group: '<span>Alpha Scans</span>' },
			],
		}
		function renderPage(num) {
			const list = document.querySelector('ul.mchap-list')
			list.innerHTML = ''
			for (const item of pages[num]) {
				const li = document.createElement('li')
				li.className = 'mchap-item'
				const titleSpan = item.title ? '<span class="mchap-row__title">' + item.title + '</span>' : ''
				const groupDiv = item.group ? '<div class="mchap-row__group">' + item.group + '</div>' : ''
				li.innerHTML =
					'<a class="mchap-row__primary" href="' + item.href + '">' +
					'<span class="mchap-row__ch">' + item.ch + '</span>' +
					titleSpan +
					'</a>' +
					groupDiv
				list.appendChild(li)
			}
			for (const btn of document.querySelectorAll('nav.npager button.npager__num')) {
				btn.classList.toggle('is-active', btn.dataset.page === String(num))
			}
		}
		document.querySelectorAll('nav.npager button.npager__num').forEach((btn) => {
			btn.addEventListener('click', () => {
				const num = Number(btn.dataset.page)
				setTimeout(() => renderPage(num), 50)
			})
		})
		renderPage(1)
	</script>
</body>
</html>`)
	})
	mux.HandleFunc("/title/test-series-fallback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html>
<html>
<head><title>Fallback Series Title</title></head>
<body>
	<div class="mpage__chapters">
		<ul class="mchap-list"></ul>
		<nav class="npager">
			<span aria-current="page">1</span>
			<button class="npager__next">Next</button>
		</nav>
	</div>
	<script>
		const pages = {
			1: [{ href: '/title/test-series-fallback/2-ch-2', ch: 'Ch.2', title: '', group: '' }],
			2: [{ href: '/title/test-series-fallback/1-ch-1', ch: 'Ch.1', title: '', group: '' }],
		}
		let current = 1
		function render() {
			const list = document.querySelector('ul.mchap-list')
			list.innerHTML = pages[current].map((item) =>
				'<li class="mchap-item"><a class="mchap-row__primary" href="' + item.href + '"><span class="mchap-row__ch">' + item.ch + '</span></a></li>'
			).join('')
			document.querySelector('[aria-current="page"]').textContent = String(current)
			document.querySelector('.npager__next').disabled = current >= 2
		}
		document.querySelector('.npager__next').addEventListener('click', () => {
			if (current < 2) {
				current++
				render()
			}
		})
		render()
	</script>
</body>
</html>`)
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

	p, err := b.Open(ctx, srv.URL+"/title/test-series")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	info, err := (Comix{}).ListSeries(ctx, p)
	if err != nil {
		t.Fatalf("ListSeries: %v", err)
	}

	if info.Site != "comix" {
		t.Errorf("Site = %q, want %q", info.Site, "comix")
	}
	if info.Title != "Bouryoku Banzai" {
		t.Errorf("Title = %q, want %q", info.Title, "Bouryoku Banzai")
	}
	if info.URL != srv.URL+"/title/test-series" {
		t.Errorf("URL = %q, want %q", info.URL, srv.URL+"/title/test-series")
	}
	if len(info.Volumes) != 0 {
		t.Errorf("Volumes = %v, want empty", info.Volumes)
	}

	want := []SeriesItem{
		{Kind: "chapter", Number: "1", Label: "Ch. 1", Title: "First", Group: "Alpha Scans", URL: srv.URL + "/title/test-series/10-ch-1"},
		{Kind: "chapter", Number: "2", Label: "Ch. 2", Title: "Second", Group: "Beta Group", URL: srv.URL + "/title/test-series/20-ch-2"},
		{Kind: "chapter", Number: "9.5", Label: "Ch. 9.5", Title: "", Group: "", URL: srv.URL + "/title/test-series/95-ch-9-5"},
		{Kind: "chapter", Number: "10", Label: "Ch. 10", Title: "Finale", Group: "Alpha Scans", URL: srv.URL + "/title/test-series/100-ch-10"},
	}
	if !reflect.DeepEqual(info.Chapters, want) {
		t.Fatalf("Chapters mismatch:\ngot:  %+v\nwant: %+v", info.Chapters, want)
	}

	// Fallback pager with [aria-current="page"], Next button, and document.title fallback.
	p2, err := b.Open(ctx, srv.URL+"/title/test-series-fallback")
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()

	info2, err := (Comix{}).ListSeries(ctx, p2)
	if err != nil {
		t.Fatalf("ListSeries (fallback): %v", err)
	}
	if info2.Title != "Fallback Series Title" {
		t.Errorf("fallback Title = %q, want %q", info2.Title, "Fallback Series Title")
	}
	want2 := []SeriesItem{
		{Kind: "chapter", Number: "1", Label: "Ch.1", URL: srv.URL + "/title/test-series-fallback/1-ch-1"},
		{Kind: "chapter", Number: "2", Label: "Ch.2", URL: srv.URL + "/title/test-series-fallback/2-ch-2"},
	}
	if !reflect.DeepEqual(info2.Chapters, want2) {
		t.Fatalf("fallback Chapters mismatch:\ngot:  %+v\nwant: %+v", info2.Chapters, want2)
	}
}

func TestComixLive(t *testing.T) {
	pageURL := liveURL(t, "MANGA_LIVE_COMIX")
	urls, captured, slots := loadLive(t, pageURL)
	if len(urls) == 0 || len(urls) != slots {
		t.Fatalf("found %d images for %d page slots", len(urls), slots)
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
