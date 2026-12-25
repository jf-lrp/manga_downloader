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
		"https://comix.li/title/2rj2-bouryoku-banzai/2596944-chapter-1",
		"https://www.comix.cc/title/x/1-chapter-1",
	} {
		if got := For(u).Name(); got != "comix" {
			t.Errorf("For(%q) = %s, want comix", u, got)
		}
	}
}

// liveURL returns the address in env, or skips the test. Live tests reach the
// real site, so they only run when asked for, e.g.
// MANGA_LIVE_COMIX=https://comix.li/title/... go test ./internal/sites/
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

	total := 0
	info, err := (Comix{}).ListSeries(WithSeriesUpdates(ctx, func(u SeriesUpdate) {
		total = u.Total
		t.Logf("update: %d new of %d", len(u.Items), u.Total)
	}), p)
	// What the page shows at the end tells a site change from a refusal.
	shown, _ := browser.Eval[string](p, `JSON.stringify({
		pager: [...document.querySelectorAll('nav.npager button')].map((b) => [b.textContent, b.getAttribute('aria-label'), b.disabled]),
		dialogs: [...document.querySelectorAll('[role="dialog"], dialog')].map((d) => [d.getAttribute('aria-label'), d.textContent.slice(0, 200)]),
		foot: document.querySelector('.mchap-foot__hint')?.textContent,
	})`)
	t.Logf("page at the end: %s", shown)
	if err != nil {
		t.Fatalf("ListSeries: %v", err)
	}
	t.Logf("title=%q chapters=%d total=%d warning=%q", info.Title, len(info.Chapters), total, info.Warning)
	for _, c := range info.Chapters[:min(5, len(info.Chapters))] {
		t.Logf("%+v", c)
	}
	if info.Warning != "" || len(info.Chapters) < total {
		t.Errorf("incomplete list: %d of %d", len(info.Chapters), total)
	}
}

func TestComixIsSeriesURL(t *testing.T) {
	c := Comix{}
	tests := []struct {
		url  string
		want bool
	}{
		{"https://comix.li/title/2rj2-bouryoku-banzai", true},
		{"comix.li/title/2rj2-bouryoku-banzai", true},
		{"https://www.comix.cc/Title/x/", true},
		{"https://comix.li/title/2rj2-bouryoku-banzai?tab=chapters", true},
		{"https://comix.li/title/2rj2-bouryoku-banzai/11896910-chapter-79", false},
		{"https://comix.li/title", false},
		{"https://comix.li/", false},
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
	b := startComixBrowser(t)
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
		{Kind: "chapter", Number: "1", Label: "Ch. 1", Title: "First", Group: "Alpha Scans", Type: TypeUnofficial, URL: srv.URL + "/title/test-series/10-ch-1"},
		{Kind: "chapter", Number: "2", Label: "Ch. 2", Title: "Second", Group: "Beta Group", Type: TypeUnofficial, URL: srv.URL + "/title/test-series/20-ch-2"},
		{Kind: "chapter", Number: "9.5", Label: "Ch. 9.5", Title: "", Group: "", URL: srv.URL + "/title/test-series/95-ch-9-5"},
		{Kind: "chapter", Number: "10", Label: "Ch. 10", Title: "Finale", Group: "Alpha Scans", Type: TypeUnofficial, URL: srv.URL + "/title/test-series/100-ch-10"},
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

// comixFakeSeries is a series page of cfg.pages pages with two chapters each
// and, like the real pager, buttons only for the pages around the current one.
// The script given to openComixFake can change cfg or replace load.
const comixFakeSeries = `<!doctype html>
<title>Fake</title>
<h1 class="mpage__title">Long Series</h1>
<div class="mpage__chapters">
	<ul class="mchap-list"></ul>
	<div class="mchap-foot__hint"></div>
	<nav class="npager"></nav>
</div>
<script>
	const cfg = { pages: 3, total: 0, clicks: 0 }
	const $ = (sel) => document.querySelector(sel)
	const row = (n, secondary) => '<li class="mchap-item"><a class="mchap-row__primary" href="/title/x/' + n + '">'
		+ '<span class="mchap-row__ch">Ch.' + n + '</span></a><div class="mchap-row__secondary">' + (secondary || '') + '</div></li>'
	function showRows(page) {
		$('.mchap-list').innerHTML = row(page * 2 - 1) + row(page * 2)
	}
	function showPager(page) {
		const total = cfg.total || cfg.pages * 2
		$('.mchap-foot__hint').textContent = 'Showing 1 to 2 of ' + total.toLocaleString('en-US') + ' items'
		const nav = $('nav.npager')
		nav.innerHTML = ''
		const add = (text, to, cls) => {
			const b = document.createElement('button')
			b.textContent = text
			b.className = cls
			b.disabled = to < 1 || to > cfg.pages
			b.onclick = () => { cfg.clicks++; load(to) }
			nav.append(b)
			return b
		}
		add('‹', page - 1, 'npager__nav')
		const from = Math.max(1, page - 1)
		for (let n = from; n <= Math.min(cfg.pages, page + (cfg.ahead ?? 1)); n++) {
			const b = add(String(n), n, 'npager__num')
			if (n === page) { b.classList.add('is-active'); b.setAttribute('aria-current', 'page') }
		}
		add('…', page, 'npager__gap')
		add(String(cfg.pages), cfg.pages, 'npager__num')
		add('›', page + 1, 'npager__nav')
	}
	function show(page) { showRows(page); showPager(page) }
	let load = show
	const blank = () => { $('.mpage__chapters').innerHTML = '' }
	/*SETUP*/
	if (cfg.start !== false) show(1)
</script>`

// startComixBrowser starts a browser, or skips the test if there is none, and
// shortens the Comix waits so the tests stay quick.
func startComixBrowser(t *testing.T) *browser.Browser {
	t.Helper()
	if _, err := browser.Locate(); errors.Is(err, browser.ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	setComix(t, &comixPagePause, 0)
	setComix(t, &comixPollInterval, 5*time.Millisecond)
	setComix(t, &comixPageWait, 150*time.Millisecond)
	setComix(t, &comixRetryWaits, []time.Duration{50 * time.Millisecond, 100 * time.Millisecond})
	setComix(t, &comixListWait, 500*time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	b, err := browser.Start(ctx, browser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	return b
}

// setComix changes a package variable until the test ends.
func setComix[T any](t *testing.T, v *T, to T) {
	t.Helper()
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// openComixFake opens html with setup run in its script.
func openComixFake(t *testing.T, ctx context.Context, b *browser.Browser, html, setup string) *browser.Page {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, strings.Replace(html, "/*SETUP*/", setup, 1))
	}))
	t.Cleanup(srv.Close)
	p, err := b.Open(ctx, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func TestComixVersionLabels(t *testing.T) {
	b := startComixBrowser(t)
	p := openComixFake(t, t.Context(), b, comixFakeSeries, `
		cfg.pages = 1
		cfg.total = 5
		const group = (name, cls) => '<a class="mchap-row__group ' + cls + '"><span>' + name + '</span></a>'
		const uploader = (name) => '<a class="mchap-row__uploader" title="Uploaded by ' + name + '"><span>' + name + '</span></a>'
		showRows = () => {
			$('.mchap-list').innerHTML = row(1, group('VIZ Media', 'is-official') + uploader('bot'))
				+ row(2, group('Alpha Scans', '') + uploader('ann'))
				+ row(3, uploader('ben'))
				+ row(4, '<a class="mchap-row__uploader" title="Uploaded by cat"></a>')
				+ row(5)
		}`)
	info, err := (Comix{}).ListSeries(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	var got [][2]string
	for _, c := range info.Chapters {
		got = append(got, [2]string{c.Group, c.Type})
	}
	want := [][2]string{
		{"VIZ Media", TypeOfficial},
		{"Alpha Scans", TypeUnofficial},
		{"ben", TypeUnofficial},
		{"cat", TypeUnofficial},
		{"", ""},
	}
	if !reflect.DeepEqual(got, want) || info.Warning != "" {
		t.Errorf("got %v, warning %q, want %v", got, info.Warning, want)
	}
}

func TestComixPaging(t *testing.T) {
	b := startComixBrowser(t)
	const stopped = "Comix stopped responding, so this list is incomplete "
	tests := []struct {
		name, setup string
		chapters    int
		warning     string
	}{
		{"over 100 pages", `cfg.pages = 120`, 240, ""},
		// Only the next button leads on; the last page's number must not be used.
		{"next button", `cfg.pages = 6; cfg.ahead = 0`, 12, ""},
		{"pager moves before the rows", `load = (n) => { showPager(n); setTimeout(() => showRows(n), 60) }`, 6, ""},
		{"rows vanish while loading", `load = (n) => { $('.mchap-list').innerHTML = ''; setTimeout(() => show(n), 60) }`, 6, ""},
		{"page arrives after the first wait", `cfg.pages = 6; load = (n) => setTimeout(() => show(n), n === 3 ? 180 : 0)`, 12, ""},
		{"second click works", `load = (n) => { if (n !== 2 || cfg.clicks > 1) show(n) }`, 6, ""},
		{"stalls", `cfg.total = 4884; load = (n) => { if (n < 3) show(n) }`, 4, stopped + "(4 of 4,884 loaded)."},
		{"list vanishes", `load = (n) => n < 3 ? show(n) : blank()`, 4, stopped + "(4 of 6 loaded)."},
		{"ends early", `cfg.total = 9`, 6, "Comix showed fewer chapters than it says it has, so this list is incomplete (6 of 9 loaded)."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := openComixFake(t, t.Context(), b, comixFakeSeries, tt.setup)
			var updates []SeriesUpdate
			ctx := WithSeriesUpdates(t.Context(), func(u SeriesUpdate) { updates = append(updates, u) })
			info, err := (Comix{}).ListSeries(ctx, p)
			if err != nil {
				t.Fatal(err)
			}
			if info.Warning != tt.warning {
				t.Errorf("Warning = %q, want %q", info.Warning, tt.warning)
			}
			if len(info.Chapters) != tt.chapters {
				t.Fatalf("got %d chapters, want %d", len(info.Chapters), tt.chapters)
			}
			var reported []SeriesItem
			for i, u := range updates {
				if (u.Title == "Long Series") != (i == 0) || len(u.Items) != 2 || u.Total < tt.chapters {
					t.Errorf("update %d = %+v", i, u)
				}
				reported = append(reported, u.Items...)
			}
			if !reflect.DeepEqual(reported, info.Chapters) {
				t.Errorf("updates gave %d chapters, not the %d returned", len(reported), len(info.Chapters))
			}
		})
	}

	t.Run("too many pages", func(t *testing.T) {
		setComix(t, &comixMaxSeriesPages, 2)
		p := openComixFake(t, t.Context(), b, comixFakeSeries, "")
		info, err := (Comix{}).ListSeries(t.Context(), p)
		if err != nil || len(info.Chapters) != 4 || !strings.Contains(info.Warning, "incomplete (4 of 6 loaded)") {
			t.Errorf("got %d chapters, warning %q, err %v", len(info.Chapters), info.Warning, err)
		}
	})

	t.Run("nothing found", func(t *testing.T) {
		p := openComixFake(t, t.Context(), b, comixFakeSeries, `cfg.start = false`)
		_, err := (Comix{}).ListSeries(t.Context(), p)
		if err == nil || !strings.Contains(err.Error(), "did not appear") {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		setComix(t, &comixPagePause, time.Minute)
		ctx, cancel := context.WithCancel(t.Context())
		p := openComixFake(t, ctx, b, comixFakeSeries, "")
		_, err := (Comix{}).ListSeries(WithSeriesUpdates(ctx, func(SeriesUpdate) { cancel() }), p)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	})

	t.Run("out of time", func(t *testing.T) {
		setComix(t, &comixPagePause, time.Minute)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		p := openComixFake(t, ctx, b, comixFakeSeries, "")
		info, err := (Comix{}).ListSeries(ctx, p)
		if err != nil || !strings.Contains(info.Warning, "too long") {
			t.Errorf("warning = %q, err = %v", info.Warning, err)
		}
	})
}

// comixDialogJS lets a fake page show and close a dialog like Comix's.
const comixDialogJS = `
	const dialog = (html) => {
		const holder = document.createElement('div')
		holder.className = 'holder'
		holder.innerHTML = html
		document.body.append(holder)
	}
	const undialog = () => document.querySelector('.holder')?.remove()
	const check = '<div role="dialog" aria-label="Security check"><div style="position:fixed;top:0">Tick the box</div></div>'
`

// comixFakeReader is a chapter page that, like the real reader, adds a page's
// image once the page is scrolled into view, unless cfg.paused is set.
const comixFakeReader = `<!doctype html>
<style>.rpage-main { height: 300px; overflow-y: auto } .rpage-page { height: 200px }</style>
<div class="rpage-main"></div>
<script>` + comixDialogJS + `
	const cfg = { paused: false }
	const main = document.querySelector('.rpage-main')
	const fill = () => {
		for (const slot of main.children) {
			const top = slot.offsetTop - main.offsetTop - main.scrollTop
			if (cfg.paused || slot.firstChild || top > 300 || top < -200) continue
			slot.innerHTML = '<img src="data:image/svg+xml,<svg xmlns=%27http://www.w3.org/2000/svg%27 width=%279%27 height=%279%27/>">'
		}
		onfill()
	}
	let onfill = () => {}
	/*SETUP*/
	main.innerHTML = '<div class="rpage-page"></div>'.repeat(14)
	main.addEventListener('scroll', fill)
	fill()
</script>`

func TestComixSecurityCheckHeadless(t *testing.T) {
	b := startComixBrowser(t)
	// Long enough that waiting it out would be noticed.
	setComix(t, &comixListWait, 20*time.Second)
	setComix(t, &comixPageWait, 20*time.Second)
	const advice = `Tick "Show browser window", try again, and complete the check in the window that opens`

	list := func(p *browser.Page) (SeriesInfo, error) { return (Comix{}).ListSeries(t.Context(), p) }
	read := func(p *browser.Page) (SeriesInfo, error) {
		_, err := (Comix{}).LoadAll(t.Context(), p)
		return SeriesInfo{}, err
	}
	tests := []struct {
		name, html, setup string
		run               func(*browser.Page) (SeriesInfo, error)
	}{
		{"list", comixFakeSeries, comixDialogJS + `cfg.start = false; dialog(check)`, list},
		{"list, labelled by a heading", comixFakeSeries, comixDialogJS + `cfg.start = false
			dialog('<section role="dialog" aria-labelledby="h">Wait</section><h2 id="h">SECURITY  CHECK</h2>')`, list},
		{"list, modal element", comixFakeSeries, comixDialogJS + `cfg.start = false
			dialog('<dialog><h2>Security check</h2></dialog>'); $('dialog').showModal()`, list},
		{"reader", comixFakeReader, `cfg.paused = true; dialog(check)`, read},
		{"reader, over the first pages", comixFakeReader, `dialog(check)`, read},
		{"reader, while scrolling", comixFakeReader, `onfill = () => {
			if (main.scrollTop > 200 && !cfg.paused) { cfg.paused = true; dialog(check) }
		}`, read},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := openComixFake(t, t.Context(), b, tt.html, tt.setup)
			start := time.Now()
			_, err := tt.run(p)
			if err == nil || err.Error() != "Comix is asking for a security check. "+advice {
				t.Errorf("err = %v", err)
			}
			if took := time.Since(start); took > 10*time.Second {
				t.Errorf("took %s to give up", took)
			}
		})
	}

	for name, setup := range map[string]string{
		"while a page loads":   `load = (n) => { if (n < 3) show(n); else { blank(); dialog(check) } }`,
		"over a finished page": `cfg.total = 4884; load = (n) => { show(n); if (n === 2) dialog(check) }`,
	} {
		t.Run("list, "+name, func(t *testing.T) {
			p := openComixFake(t, t.Context(), b, comixFakeSeries, comixDialogJS+setup)
			info, err := list(p)
			if err != nil {
				t.Fatal(err)
			}
			if len(info.Chapters) != 4 || !strings.HasPrefix(info.Warning, "Comix is asking for a security check, so this list is incomplete (4 of ") || !strings.HasSuffix(info.Warning, advice+".") {
				t.Errorf("got %d chapters, warning %q", len(info.Chapters), info.Warning)
			}
			if name == "while a page loads" {
				return
			}
			if clicks, err := browser.Eval[int](p, `cfg.clicks`); err != nil || clicks != 1 {
				t.Errorf("clicked %d times (err %v), want no click under the dialog", clicks, err)
			}
		})
	}
}

func TestComixIgnoresOtherDialogs(t *testing.T) {
	b := startComixBrowser(t)
	for name, html := range map[string]string{
		"unrelated":   `<div role="dialog" aria-label="Sign in">Welcome back</div>`,
		"not showing": `<div role="dialog" aria-label="Security check" style="display:none">Tick the box</div>`,
		"faded out":   `<div style="opacity:0"><div role="dialog" aria-label="Security check">Tick the box</div></div>`,
		"empty":       `<div role="dialog" aria-label="Security check"></div>`,
		"aria-hidden": `<div aria-hidden="true"><div role="dialog">Security check</div></div>`,
	} {
		t.Run(name, func(t *testing.T) {
			setup := comixDialogJS + fmt.Sprintf("dialog(%q)", html)
			info, err := (Comix{}).ListSeries(t.Context(), openComixFake(t, t.Context(), b, comixFakeSeries, setup))
			if err != nil || len(info.Chapters) != 6 || info.Warning != "" {
				t.Errorf("list: %d chapters, warning %q, err %v", len(info.Chapters), info.Warning, err)
			}
			if name != "unrelated" {
				return // the reader uses the same check
			}
			p := openComixFake(t, t.Context(), b, comixFakeReader, fmt.Sprintf("dialog(%q)", html))
			if _, err := (Comix{}).LoadAll(t.Context(), p); err != nil {
				t.Errorf("reader: %v", err)
			}
		})
	}
}

// TestComixSecurityCheckVisible stands in for a user who completes the check
// by having the page close the dialog itself after a while.
func TestComixSecurityCheckVisible(t *testing.T) {
	b := startComixBrowser(t)
	setComix(t, &comixVisible, func(*browser.Page) bool { return true })
	// The user takes longer than any other wait.
	const solve = `const solve = (then) => setTimeout(() => { undialog(); then() }, 900)
	`

	t.Run("list", func(t *testing.T) {
		for name, setup := range map[string]string{
			"at the start": `cfg.start = false; dialog(check); solve(() => show(1))`,
			"part way": `let asked = false; load = (n) => {
				if (n !== 2 || asked) return show(n)
				asked = true
				dialog(check)
				solve(() => show(2))
			}`,
			"over a finished page": `load = (n) => { show(n); if (n === 2) { dialog(check); solve(() => {}) } }`,
			"page asked for again": `let ok = true; load = (n) => {
				if (n === 2 && ok) { ok = false; dialog(check); solve(() => {}) } else show(n)
			}`,
		} {
			t.Run(name, func(t *testing.T) {
				p := openComixFake(t, t.Context(), b, comixFakeSeries, comixDialogJS+solve+setup)
				info, err := (Comix{}).ListSeries(t.Context(), p)
				if err != nil || len(info.Chapters) != 6 || info.Warning != "" {
					t.Errorf("got %d chapters, warning %q, err %v", len(info.Chapters), info.Warning, err)
				}
			})
		}
	})

	t.Run("page reloads", func(t *testing.T) {
		p := openComixFake(t, t.Context(), b, comixFakeSeries, comixDialogJS+solve+`
			if (!sessionStorage.done) {
				cfg.start = false
				dialog(check)
				solve(() => { sessionStorage.done = 1; location.reload() })
			}`)
		info, err := (Comix{}).ListSeries(t.Context(), p)
		if err != nil || len(info.Chapters) != 6 || info.Warning != "" {
			t.Errorf("got %d chapters, warning %q, err %v", len(info.Chapters), info.Warning, err)
		}
	})

	// The pages passed by while the check was up have to be loaded after it.
	for name, ms := range map[string]int{
		"reader, done after scrolling": 5000,
		"reader, done before the end":  1200,
	} {
		t.Run(name, func(t *testing.T) {
			p := openComixFake(t, t.Context(), b, comixFakeReader, fmt.Sprintf(`let asked = false
				onfill = () => {
					if (main.scrollTop < 200 || asked) return
					asked = cfg.paused = true
					dialog(check)
					setTimeout(() => { undialog(); cfg.paused = false }, %d)
				}`, ms))
			if _, err := (Comix{}).LoadAll(t.Context(), p); err != nil {
				t.Error(err)
			}
		})
	}

	t.Run("not completed", func(t *testing.T) {
		setComix(t, &comixCheckWait, 200*time.Millisecond)
		p := openComixFake(t, t.Context(), b, comixFakeSeries, comixDialogJS+`cfg.start = false; dialog(check)`)
		if _, err := (Comix{}).ListSeries(t.Context(), p); !errors.Is(err, errComixCheckTimeout) {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		p := openComixFake(t, ctx, b, comixFakeSeries, comixDialogJS+`cfg.start = false; dialog(check)`)
		time.AfterFunc(200*time.Millisecond, cancel)
		if _, err := (Comix{}).ListSeries(ctx, p); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	})
}

func TestComixThousands(t *testing.T) {
	for n, want := range map[int]string{0: "0", 100: "100", 4884: "4,884", 1234567: "1,234,567"} {
		if got := comixThousands(n); got != want {
			t.Errorf("comixThousands(%d) = %q, want %q", n, got, want)
		}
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
