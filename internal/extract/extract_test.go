package extract

import (
	"reflect"
	"strings"
	"testing"
)

const page = "https://site.test/manga/ch1/index.html"

func images(t *testing.T, html string, opts Options) []string {
	t.Helper()
	got, err := Images(strings.NewReader(html), page, opts)
	if err != nil {
		t.Fatalf("Images: %v", err)
	}
	return got
}

func TestImagesKeepsPageOrder(t *testing.T) {
	html := `<html><head>
		<style>.hero { background: url("/img/hero.jpg") } @font-face { src: url(font.woff2) }</style>
	</head><body>
		<img src="01.jpg">
		<div style="color: red; background-image: url('bg.png')"></div>
		<img src="data:image/gif;base64,R0lGOD" data-src="02.jpg">
		<picture>
			<source srcset="03.avif 1x, 03@2x.avif 2x" type="image/avif">
			<img src="03.jpg">
		</picture>
		<img srcset="04-small.jpg 400w, 04-large.jpg 1200w, 04-mid.jpg 800w" src="04-small.jpg">
		<img data-lazy-src="//cdn.test/05.webp">
		<img src="01.jpg">
		<img src="https://other.test/06.png#frag">
	</body></html>`
	pages := []string{
		"https://site.test/manga/ch1/01.jpg",
		"https://site.test/manga/ch1/02.jpg",
		"https://site.test/manga/ch1/03@2x.avif",
		"https://site.test/manga/ch1/04-large.jpg",
		"https://cdn.test/05.webp",
		"https://other.test/06.png",
	}
	if got := images(t, html, Options{}); !reflect.DeepEqual(got, pages) {
		t.Errorf("default:\ngot  %q\nwant %q", got, pages)
	}

	withBackgrounds := append([]string{
		"https://site.test/img/hero.jpg",
		pages[0],
		"https://site.test/manga/ch1/bg.png",
	}, pages[1:]...)
	if got := images(t, html, Options{CSSBackgrounds: true}); !reflect.DeepEqual(got, withBackgrounds) {
		t.Errorf("CSSBackgrounds:\ngot  %q\nwant %q", got, withBackgrounds)
	}
}

func TestImagesSkipsNonHTTP(t *testing.T) {
	html := `<img src="data:image/png;base64,AA"><img src="blob:https://site.test/x">
		<img src="javascript:void(0)"><img src=""><img src="ok.jpg">`
	want := []string{"https://site.test/manga/ch1/ok.jpg"}
	if got := images(t, html, Options{}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestImagesUsesBaseHref(t *testing.T) {
	html := `<head><base href="https://cdn.test/pages/"></head><img src="p1.jpg">`
	want := []string{"https://cdn.test/pages/p1.jpg"}
	if got := images(t, html, Options{}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestImagesScope(t *testing.T) {
	html := `<header><img src="logo.png"></header>
		<div id="reader" style="background: url(reader-bg.jpg)"><img src="p1.jpg"><img src="p2.jpg"></div>
		<footer><img src="ad.gif"></footer>`
	want := []string{
		"https://site.test/manga/ch1/reader-bg.jpg",
		"https://site.test/manga/ch1/p1.jpg",
		"https://site.test/manga/ch1/p2.jpg",
	}
	if got := images(t, html, Options{Scope: "#reader", CSSBackgrounds: true}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, err := Images(strings.NewReader(html), page, Options{Scope: "#missing"}); err == nil {
		t.Error("expected an error for a scope that matches nothing")
	}
}

func TestImagesScopeMatchesEverySlot(t *testing.T) {
	html := `<main><div class="slot"><img src="p1.jpg"></div>
		<div class="slot"><img src="p2.jpg"></div>
		<section class="comments"><img src="avatar.png"></section>
		<div class="slot"><img src="p3.jpg"></div></main>`
	want := []string{
		"https://site.test/manga/ch1/p1.jpg",
		"https://site.test/manga/ch1/p2.jpg",
		"https://site.test/manga/ch1/p3.jpg",
	}
	if got := images(t, html, Options{Scope: ".slot"}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPickLargest(t *testing.T) {
	tests := map[string]string{
		"":                                    "",
		"a.jpg":                               "a.jpg",
		"a.jpg 1x, b.jpg 2x":                  "b.jpg",
		"a.jpg 800w, b.jpg 1600w, c.jpg 400w": "b.jpg",
		"a.jpg, b.jpg 1.5x":                   "b.jpg",
		"a.jpg 2x, b.jpg 2x":                  "a.jpg",
		"a.jpg 400w,b.jpg 900w":               "b.jpg",
		"https://res.test/w_400,h_600/p.jpg 400w, https://res.test/w_800,h_1200/p.jpg 800w": "https://res.test/w_800,h_1200/p.jpg",
	}
	for in, want := range tests {
		if got := PickLargest(in); got != want {
			t.Errorf("PickLargest(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOrderedUnique(t *testing.T) {
	got := OrderedUnique([]string{"b", "", "a", "b", "c", "a"})
	want := []string{"b", "a", "c"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTitle(t *testing.T) {
	if got := Title(strings.NewReader(`<html><head><title>  Young Maid Sisters - Chapter 1  </title></head></html>`)); got != "Young Maid Sisters - Chapter 1" {
		t.Errorf("Title = %q", got)
	}
	if got := Title(strings.NewReader(`<body>no title</body>`)); got != "" {
		t.Errorf("empty Title = %q", got)
	}
}
