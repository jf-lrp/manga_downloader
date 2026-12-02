package source

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/browser"
	"github.com/jf-lrp/manga_downloader/internal/fetch"
)

type site struct {
	*httptest.Server
	mu   sync.Mutex
	hits map[string]int
}

func newSite(t *testing.T) *site {
	t.Helper()
	s := &site{hits: make(map[string]int)}
	mux := http.NewServeMux()
	mux.HandleFunc("/static.html", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<title>My Manga - Chapter 1</title><img src="/img/a.png">`))
	})
	mux.HandleFunc("/scripted.html", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<head><title>Scripted - Chapter 2</title></head><body><script>
			const img = document.createElement('img'); img.src = '/img/b.png'; document.body.append(img)
		</script></body>`))
	})
	mux.HandleFunc("/img/", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.hits[r.URL.Path]++
		s.mu.Unlock()
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`))
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func (s *site) hitsFor(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[path]
}

func TestDiscoverStaticPageSkipsBrowser(t *testing.T) {
	srv := newSite(t)
	src := New(fetch.New(5*time.Second), Options{})
	defer src.Close()

	urls, err := src.Discover(context.Background(), srv.URL+"/static.html")
	if want := []string{srv.URL + "/img/a.png"}; err != nil || !reflect.DeepEqual(urls, want) {
		t.Fatalf("Discover = %q, %v; want %q", urls, err, want)
	}
	if src.browser != nil {
		t.Error("the browser started for a page that plain HTML handles")
	}
	if got := src.Title(srv.URL + "/static.html"); got != "My Manga - Chapter 1" {
		t.Errorf("Title = %q", got)
	}
}

func TestDiscoverFallsBackToBrowser(t *testing.T) {
	if _, err := browser.Locate(); errors.Is(err, browser.ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	srv := newSite(t)
	src := New(fetch.New(5*time.Second), Options{})
	defer src.Close()
	ctx := context.Background()

	urls, err := src.Discover(ctx, srv.URL+"/scripted.html")
	want := srv.URL + "/img/b.png"
	if err != nil || !reflect.DeepEqual(urls, []string{want}) {
		t.Fatalf("Discover = %q, %v; want [%s]", urls, err, want)
	}
	if got := src.Title(srv.URL + "/scripted.html"); got != "Scripted - Chapter 2" {
		t.Errorf("Title = %q", got)
	}

	img, err := src.Fetch(ctx, want, srv.URL+"/scripted.html")
	if err != nil || len(img.Data) == 0 || img.ContentType != "image/svg+xml" {
		t.Fatalf("Fetch = %+v, %v", img, err)
	}
	if n := srv.hitsFor("/img/b.png"); n != 1 {
		t.Errorf("image requested %d times, want once (by the browser only)", n)
	}
	if n := len(src.captured); n != 0 {
		t.Errorf("%d captured images still held after being fetched", n)
	}

	// An image the browser never loaded is downloaded normally.
	if _, err := src.Fetch(ctx, srv.URL+"/img/c.png", ""); err != nil || srv.hitsFor("/img/c.png") != 1 {
		t.Errorf("uncaptured Fetch: %v, hits %d", err, srv.hitsFor("/img/c.png"))
	}
}

func TestConvertUsesBrowserForWebP(t *testing.T) {
	if _, err := browser.Locate(); errors.Is(err, browser.ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	src := New(fetch.New(5*time.Second), Options{})
	defer src.Close()
	var buf bytes.Buffer
	png.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8)))

	if _, err := src.Convert(context.Background(), buf.Bytes(), "jpg"); err != nil || src.browser != nil {
		t.Fatalf("jpg: err %v, browser started %v; want Go to handle it", err, src.browser != nil)
	}
	out, err := src.Convert(context.Background(), buf.Bytes(), "webp")
	if err != nil || !bytes.Contains(out[:min(len(out), 16)], []byte("WEBP")) {
		t.Fatalf("webp: %v", err)
	}
}

// TestStartBrowserFallsBackWhenProfileBusy holds the profile with another
// browser, which makes a new one exit at once ("chrome failed to start"), and
// checks that the source still gets a working browser.
func TestStartBrowserFallsBackWhenProfileBusy(t *testing.T) {
	if _, err := browser.Locate(); errors.Is(err, browser.ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	defer func(old time.Duration) { startRetryDelay = old }(startRetryDelay)
	startRetryDelay = 100 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	profile := t.TempDir()
	holder, err := browser.Start(ctx, browser.Options{ProfileDir: profile})
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if b, err := browser.Start(ctx, browser.Options{ProfileDir: profile}); err == nil {
		b.Close()
		t.Skip("this browser shares a busy profile, so the failure cannot be reproduced")
	}

	srv := newSite(t)
	src := New(fetch.New(5*time.Second), Options{Browser: browser.Options{ProfileDir: profile}})
	defer src.Close()
	urls, err := src.Discover(ctx, srv.URL+"/scripted.html")
	if err != nil || len(urls) != 1 {
		t.Fatalf("Discover with a busy profile = %q, %v; want the page image", urls, err)
	}
}
