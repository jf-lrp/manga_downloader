package sites

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/browser"
)

func TestHasLabel(t *testing.T) {
	tests := map[string]bool{
		"comix.to":     true,
		"www.comix.to": true,
		"COMIX.cc":     true,
		"notcomix.to":  false,
		"comix-x.to":   false,
	}
	for host, want := range tests {
		if got := hasLabel(host, "comix"); got != want {
			t.Errorf("hasLabel(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestForFallsBackToGeneric(t *testing.T) {
	for _, u := range []string{"https://example.com/ch/1", "not a url"} {
		if got := For(u).Name(); got != "generic" {
			t.Errorf("For(%q) = %s, want generic", u, got)
		}
	}
}

// TestScrollToEndLoadsLazyImages serves a tall page whose images only get a
// src once they scroll into view.
func TestScrollToEndLoadsLazyImages(t *testing.T) {
	if _, err := browser.Locate(); errors.Is(err, browser.ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	var slots strings.Builder
	for i := 1; i <= 8; i++ {
		fmt.Fprintf(&slots, `<img data-src="/img/%d.svg" style="display:block;width:300px;height:900px">`, i)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<body>%s<script>
			const io = new IntersectionObserver((entries) => {
				for (const e of entries) if (e.isIntersecting) { e.target.src = e.target.dataset.src; io.unobserve(e.target) }
			})
			document.querySelectorAll('img').forEach((img) => io.observe(img))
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
	p, err := b.Open(ctx, srv.URL+"/page")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	if err := ScrollToEnd(p, "", 30*time.Second); err != nil {
		t.Fatalf("ScrollToEnd: %v", err)
	}
	loaded, err := browser.Eval[int](p, `[...document.images].filter((i) => i.src && i.complete).length`)
	if err != nil || loaded != 8 {
		t.Errorf("loaded %d of 8 lazy images (%v)", loaded, err)
	}
}
