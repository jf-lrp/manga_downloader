package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
