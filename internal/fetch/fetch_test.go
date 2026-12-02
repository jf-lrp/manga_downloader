package fetch

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc"})
		w.Write([]byte("<img src=a.jpg>"))
	})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/img", http.StatusFound)
	})
	mux.HandleFunc("/img", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != UserAgent {
			http.Error(w, "bad agent", http.StatusForbidden)
			return
		}
		if c, err := r.Cookie("session"); err != nil || c.Value != "abc" {
			http.Error(w, "no cookie", http.StatusForbidden)
			return
		}
		if r.Referer() != "http://"+r.Host+"/page" {
			http.Error(w, "bad referer", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("png-bytes"))
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestPageThenImageWithRedirectAndCookies(t *testing.T) {
	srv := newServer(t)
	c := New(5 * time.Second)
	ctx := context.Background()

	body, final, err := c.Page(ctx, srv.URL+"/page")
	if err != nil || string(body) != "<img src=a.jpg>" || final != srv.URL+"/page" {
		t.Fatalf("Page = %q, %q, %v", body, final, err)
	}

	img, err := c.Image(ctx, srv.URL+"/moved", srv.URL+"/page")
	if err != nil {
		t.Fatalf("Image: %v", err)
	}
	if string(img.Data) != "png-bytes" || img.ContentType != "image/png" || img.FinalURL != srv.URL+"/img" {
		t.Errorf("Image = %+v", img)
	}
}

func TestStatusError(t *testing.T) {
	srv := newServer(t)
	_, err := New(5*time.Second).Image(context.Background(), srv.URL+"/missing", "")
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusNotFound {
		t.Fatalf("err = %v, want a 404 StatusError", err)
	}
	if se.Error() != "HTTP 404 Not Found" {
		t.Errorf("Error() = %q", se.Error())
	}
}

func TestTimeout(t *testing.T) {
	srv := newServer(t)
	start := time.Now()
	_, err := New(200*time.Millisecond).Image(context.Background(), srv.URL+"/slow", "")
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("timeout took %v", elapsed)
	}
}

func TestAddCookies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("clearance")
		if err != nil {
			http.Error(w, "no cookie", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte(c.Value))
	}))
	defer srv.Close()

	c := New(5 * time.Second)
	c.AddCookies([]*http.Cookie{
		{Name: "clearance", Value: "ok", Domain: "127.0.0.1", Path: "/"},
		{Name: "ignored", Value: "x"},
	})
	img, err := c.Image(context.Background(), srv.URL+"/img", "")
	if err != nil || string(img.Data) != "ok" {
		t.Fatalf("Image = %q, %v; want the browser cookie sent", img.Data, err)
	}
}

func TestParallelDownloadsReuseConnections(t *testing.T) {
	var mu sync.Mutex
	opened := 0
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(20 * time.Millisecond)
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("png"))
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			mu.Lock()
			opened++
			mu.Unlock()
		}
	}
	srv.Start()
	defer srv.Close()

	c := New(5 * time.Second)
	for range 3 {
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := c.Image(context.Background(), srv.URL+"/img", ""); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
	}
	if opened > 4 {
		t.Errorf("opened %d connections for 3 rounds of 4 parallel downloads, want 4", opened)
	}
}

func TestAddCookiesKeepsHostOnlyCookies(t *testing.T) {
	c := New(5 * time.Second)
	c.AddCookies([]*http.Cookie{
		{Name: "host", Value: "1", Domain: "img.example.test", Path: "/"},
		{Name: "shared", Value: "2", Domain: ".example.test", Path: "/"},
	})
	names := func(rawURL string) []string {
		u, _ := url.Parse(rawURL)
		var out []string
		for _, ck := range c.http.Jar.Cookies(u) {
			out = append(out, ck.Name)
		}
		slices.Sort(out)
		return out
	}
	if got := names("https://img.example.test/a.png"); !slices.Equal(got, []string{"host", "shared"}) {
		t.Errorf("img.example.test gets %v, want host and shared", got)
	}
	if got := names("https://cdn.img.example.test/a.png"); !slices.Equal(got, []string{"shared"}) {
		t.Errorf("a subdomain gets %v, want only the shared cookie", got)
	}
}

func TestRetriesTransientStatusAndRespectsRetryAfter(t *testing.T) {
	defer func(old time.Duration) { retryBaseDelay = old }(retryBaseDelay)
	retryBaseDelay = 10 * time.Millisecond

	var hits503, hits429, hits404 atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/flaky":
			if hits503.Add(1) < 3 {
				http.Error(w, "busy", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("ok-503"))
		case "/ratelimit":
			if hits429.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				http.Error(w, "slow down", http.StatusTooManyRequests)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("ok-429"))
		case "/missing":
			hits404.Add(1)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := New(5 * time.Second)
	img, err := c.Image(context.Background(), srv.URL+"/flaky", "")
	if err != nil || string(img.Data) != "ok-503" || hits503.Load() != 3 {
		t.Fatalf("503 retry: data=%q err=%v hits=%d", img.Data, err, hits503.Load())
	}

	img, err = c.Image(context.Background(), srv.URL+"/ratelimit", "")
	if err != nil || string(img.Data) != "ok-429" || hits429.Load() != 2 {
		t.Fatalf("429 retry: data=%q err=%v hits=%d", img.Data, err, hits429.Load())
	}

	if _, err := c.Image(context.Background(), srv.URL+"/missing", ""); err == nil || hits404.Load() != 1 {
		t.Fatalf("404 should not retry: err=%v hits=%d", err, hits404.Load())
	}
}

func TestRetryAbortsOnCancel(t *testing.T) {
	defer func(old time.Duration) { retryBaseDelay = old }(retryBaseDelay)
	retryBaseDelay = 2 * time.Second

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(40 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err := New(5*time.Second).Image(ctx, srv.URL+"/busy", "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("retry cancel took %v", elapsed)
	}
}
