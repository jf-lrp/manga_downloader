package sites

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/browser"
)

func TestHasLabel(t *testing.T) {
	tests := map[string]bool{
		"comix.li":     true,
		"comix.to":     true,
		"www.comix.li": true,
		"COMIX.cc":     true,
		"notcomix.li":  false,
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

func TestRegisteredNames(t *testing.T) {
	names := RegisteredNames()
	if !slices.Contains(names, "comix") || !slices.Contains(names, "mangafire") {
		t.Errorf("RegisteredNames() = %v, want comix and mangafire", names)
	}
}

func TestIsSeriesURLAndSortSeriesItems(t *testing.T) {
	if !IsSeriesURL("https://mangafire.to/title/82043-bouryoku-banzai") {
		t.Error("expected mangafire series URL to match")
	}
	if !IsSeriesURL("comix.li/title/2rj2-bouryoku-banzai") {
		t.Error("expected comix series URL without scheme to match")
	}
	if IsSeriesURL("https://mangafire.to/title/82043-bouryoku-banzai/chapter/123") {
		t.Error("chapter URL should not match IsSeriesURL")
	}
	if IsSeriesURL("https://comix.li/title/2rj2-bouryoku-banzai/11896910-chapter-79") {
		t.Error("comix chapter URL should not match IsSeriesURL")
	}
	if IsSeriesURL("https://example.com/title/foo") {
		t.Error("unknown site should not match IsSeriesURL")
	}

	items := []SeriesItem{
		{Number: "79", Label: "Ch. 79"},
		{Number: "60.5", Label: "Ch. 60.5"},
		{Number: "2", Label: "Ch. 2"},
		{Number: "10", Label: "Ch. 10"},
	}
	SortSeriesItems(items)
	got := []string{items[0].Number, items[1].Number, items[2].Number, items[3].Number}
	want := []string{"2", "10", "60.5", "79"}
	if !slices.Equal(got, want) {
		t.Errorf("SortSeriesItems = %v, want %v", got, want)
	}
}

type progressUpdate struct {
	done, total int
}

func TestProgressContext(t *testing.T) {
	// No-op when no callback is attached.
	ReportProgress(context.Background(), 1, 5)
	ReportProgress(nil, 1, 5) //nolint:staticcheck // intentionally testing nil ctx safety

	var got []progressUpdate
	ctx := WithProgress(context.Background(), func(done, total int) {
		got = append(got, progressUpdate{done, total})
	})
	// Nil callback leaves ctx unchanged (preserving the existing callback).
	if WithProgress(ctx, nil) != ctx {
		t.Error("WithProgress(ctx, nil) did not return ctx unchanged")
	}

	ReportProgress(ctx, 1, 3)
	ReportProgress(ctx, 3, 3)
	want := []progressUpdate{{1, 3}, {3, 3}}
	if !slices.Equal(got, want) {
		t.Errorf("progress updates = %v, want %v", got, want)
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

	var updates []progressUpdate
	progCtx := WithProgress(ctx, func(done, total int) {
		updates = append(updates, progressUpdate{done, total})
	})
	if err := ScrollToEndWithProgress(progCtx, p, "", "", 30*time.Second); err != nil {
		t.Fatalf("ScrollToEndWithProgress: %v", err)
	}
	if len(updates) == 0 {
		t.Fatal("expected progress updates, got none")
	}
	for i, u := range updates {
		if u.total <= 0 || u.done < 0 || u.done > u.total {
			t.Errorf("updates[%d] = %+v, want 0 <= done <= total and total > 0", i, u)
		}
	}
	last := updates[len(updates)-1]
	if last.done != last.total {
		t.Errorf("final progress = %+v, want done == total", last)
	}
	loaded, err := browser.Eval[int](p, `[...document.images].filter((i) => i.src && i.complete).length`)
	if err != nil || loaded != 8 {
		t.Errorf("loaded %d of 8 lazy images (%v)", loaded, err)
	}
}

func TestScrollToEndWithSlotsAndCancel(t *testing.T) {
	if _, err := browser.Locate(); errors.Is(err, browser.ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	var slots strings.Builder
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&slots, `<div class="slot" style="height:900px"><img data-src="/img/%d.svg" style="display:block;width:300px;height:900px"></div>`, i)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<body>%s<script>
			const io = new IntersectionObserver((entries) => {
				for (const e of entries) if (e.isIntersecting) {
					const img = e.target.querySelector('img')
					if (img && !img.src) img.src = img.dataset.src
					io.unobserve(e.target)
				}
			})
			document.querySelectorAll('.slot').forEach((s) => io.observe(s))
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

	// Verify slot-based progress reaches (6, 6).
	p1, err := b.Open(ctx, srv.URL+"/page")
	if err != nil {
		t.Fatal(err)
	}
	defer p1.Close()
	var slotUpdates []progressUpdate
	err = ScrollToEndWithProgress(WithProgress(ctx, func(done, total int) {
		slotUpdates = append(slotUpdates, progressUpdate{done, total})
	}), p1, "", ".slot", 30*time.Second)
	if err != nil {
		t.Fatalf("ScrollToEndWithProgress (slots): %v", err)
	}
	if len(slotUpdates) == 0 || slotUpdates[len(slotUpdates)-1] != (progressUpdate{6, 6}) {
		t.Errorf("slot progress updates = %v, want final (6, 6)", slotUpdates)
	}

	// Verify context cancellation stops scrolling promptly.
	p2, err := b.Open(ctx, srv.URL+"/page")
	if err != nil {
		t.Fatal(err)
	}
	defer p2.Close()
	stepCtx, stepCancel := context.WithCancel(ctx)
	defer stepCancel()
	steps := 0
	err = ScrollToEndWithProgress(WithProgress(stepCtx, func(done, total int) {
		steps++
		if steps >= 2 {
			stepCancel()
		}
	}), p2, "", ".slot", 30*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if steps != 2 {
		t.Errorf("steps = %d, want 2 before cancel took effect", steps)
	}
}

func TestReportSeries(t *testing.T) {
	ReportSeries(context.Background(), SeriesUpdate{Total: 1})

	var got []SeriesUpdate
	ctx := WithSeriesUpdates(context.Background(), func(u SeriesUpdate) { got = append(got, u) })
	ReportSeries(ctx, SeriesUpdate{Total: 2})
	if len(got) != 1 || got[0].Total != 2 {
		t.Errorf("updates = %+v, want one with Total 2", got)
	}
}
