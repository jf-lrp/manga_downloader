package sites

import (
	"context"
	"fmt"
	"os"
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
