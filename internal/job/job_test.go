package job

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/convert"
	"github.com/jf-lrp/manga_downloader/internal/dedup"
	"github.com/jf-lrp/manga_downloader/internal/extract"
	"github.com/jf-lrp/manga_downloader/internal/fetch"
	"github.com/jf-lrp/manga_downloader/internal/naming"
	"github.com/jf-lrp/manga_downloader/internal/sites"
)

func pngOf(w, h int) []byte {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h)))
	return buf.Bytes()
}

func jpegOf(w, h int) []byte {
	var buf bytes.Buffer
	jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h)), nil)
	return buf.Bytes()
}

// newSite serves two chapter pages. The first image is slow so downloads
// finish out of order.
func newSite(t *testing.T) *httptest.Server {
	t.Helper()
	page := pngOf(800, 1200)
	pages := map[string]string{
		"/ch1.html": `<img src="/img/p1.png"><img src="/img/icon.png"><img src="/img/missing.png">
			<img src="/img/p1.png"><img src="/img/html.png"><img data-src="/img/moved">`,
		"/ch2.html":   `<img src="/img/p1.png"><img src="/img/octet"><img src="/img/p3.png">`,
		"/mixed.html": `<img src="/img/p3.png"><img src="/img/photo.jpg"><img src="/img/octet">`,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		html, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, html)
	})
	serve := func(contentType string, data []byte, delay time.Duration) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(delay)
			w.Header().Set("Content-Type", contentType)
			w.Write(data)
		}
	}
	mux.HandleFunc("/img/p1.png", serve("image/png", page, 150*time.Millisecond))
	mux.HandleFunc("/img/icon.png", serve("image/png", pngOf(16, 16), 0))
	mux.HandleFunc("/img/html.png", serve("text/html", []byte("<html>blocked</html>"), 0))
	mux.HandleFunc("/img/real.jpg", serve("image/png", page, 0))
	mux.HandleFunc("/img/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/img/real.jpg", http.StatusFound)
	})
	mux.HandleFunc("/img/octet", serve("application/octet-stream", page, 0))
	mux.HandleFunc("/img/p3.png", serve("image/png", page, 0))
	mux.HandleFunc("/img/photo.jpg", serve("image/jpeg", jpegOf(300, 400), 0))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func run(t *testing.T, srv *httptest.Server, opts Options, pages ...string) (Result, []Event) {
	t.Helper()
	var events []Event
	j := NewStatic(opts, fetch.New(5*time.Second), extract.Options{})
	j.OnEvent = func(ev Event) { events = append(events, ev) }
	for i, p := range pages {
		pages[i] = srv.URL + p
	}
	res, err := j.Run(context.Background(), pages)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res, events
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestRunOrdersAcrossPages(t *testing.T) {
	srv := newSite(t)
	dir := t.TempDir()
	res, events := run(t, srv, Options{OutputDir: dir}, "/ch1.html", "/ch2.html")

	saved := []string{"001.png", "002.png", "003.png", "004.png", "005.png"}
	if !reflect.DeepEqual(res.Saved, saved) {
		t.Errorf("Saved = %q, want %q", res.Saved, saved)
	}
	if got := listDir(t, dir); !reflect.DeepEqual(got, saved) {
		t.Errorf("folder = %q, want %q", got, saved)
	}
	if res.Found != 7 {
		t.Errorf("Found = %d, want 7 (duplicates across pages removed)", res.Found)
	}
	if len(res.Failed) != 1 || res.Failed[0].Reason != "HTTP 404 Not Found" {
		t.Errorf("Failed = %+v", res.Failed)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Reason != "not an image (text/html)" {
		t.Errorf("Skipped = %+v", res.Skipped)
	}

	// Each link is read and saved before the next is read; progress counts
	// per link.
	var steps []string
	for _, ev := range events {
		if ev.Kind == Discovering {
			steps = append(steps, fmt.Sprintf("read %d/%d", ev.Link, ev.Links))
		} else {
			steps = append(steps, fmt.Sprintf("%d:%d/%d", ev.Link, ev.Done, ev.Total))
		}
	}
	want := []string{"read 1/2", "1:1/5", "1:2/5", "1:3/5", "1:4/5", "1:5/5", "read 2/2", "2:1/2", "2:2/2"}
	if !slices.Equal(steps, want) {
		t.Errorf("events = %v\nwant     %v", steps, want)
	}
}

func TestRunContinuesNumbering(t *testing.T) {
	srv := newSite(t)
	dir := t.TempDir()
	run(t, srv, Options{OutputDir: dir}, "/ch2.html")
	res, _ := run(t, srv, Options{OutputDir: dir}, "/ch2.html")
	want := []string{"004.png", "005.png", "006.png"}
	if !reflect.DeepEqual(res.Saved, want) {
		t.Errorf("second run Saved = %q, want %q", res.Saved, want)
	}
}

func TestRunFilters(t *testing.T) {
	srv := newSite(t)
	tests := []struct {
		name string
		opts Options
		want []string
	}{
		{"min dimensions", Options{MinWidth: 100, MinHeight: 100}, []string{"001.png", "002.png"}},
		{"min bytes", Options{MinBytes: 1000}, []string{"001.png", "002.png"}},
		{"types", Options{Types: []string{"JPEG", ".webp"}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.opts.OutputDir = t.TempDir()
			res, _ := run(t, srv, tt.opts, "/ch1.html")
			if !reflect.DeepEqual(res.Saved, tt.want) {
				t.Errorf("Saved = %q, want %q", res.Saved, tt.want)
			}
		})
	}
}

func TestRunRecordsFailedPage(t *testing.T) {
	srv := newSite(t)
	res, _ := run(t, srv, Options{OutputDir: t.TempDir()}, "/gone.html", "/ch2.html")
	if len(res.Saved) != 3 {
		t.Errorf("Saved = %q, want the 3 images from ch2", res.Saved)
	}
	if len(res.Failed) != 1 || res.Failed[0].Reason != "page: HTTP 404 Not Found" {
		t.Errorf("Failed = %+v", res.Failed)
	}
	if want := []string{srv.URL + "/gone.html"}; !reflect.DeepEqual(res.FailedPages, want) {
		t.Errorf("FailedPages = %q, want %q", res.FailedPages, want)
	}
}

func TestRunCancel(t *testing.T) {
	srv := newSite(t)
	ctx, cancel := context.WithCancel(context.Background())
	j := NewStatic(Options{OutputDir: t.TempDir()}, fetch.New(5*time.Second), extract.Options{})
	j.OnEvent = func(ev Event) {
		if ev.Kind == Discovering {
			cancel()
		}
	}
	res, err := j.Run(ctx, []string{srv.URL + "/ch1.html", srv.URL + "/ch2.html"})
	if err != context.Canceled {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if len(res.Saved) != 0 || len(res.Failed) != 0 {
		t.Errorf("cancelled run reported %+v", res)
	}
}

func TestRunConvertsToCommonType(t *testing.T) {
	srv := newSite(t)
	dir := t.TempDir()
	res, events := run(t, srv, Options{OutputDir: dir}, "/mixed.html")

	want := []string{"001.png", "002.png", "003.png"}
	if !reflect.DeepEqual(res.Saved, want) {
		t.Errorf("Saved = %q, want %q", res.Saved, want)
	}
	if got := listDir(t, dir); !reflect.DeepEqual(got, want) {
		t.Errorf("folder = %q, want %q", got, want)
	}
	data, err := os.ReadFile(filepath.Join(dir, "002.png"))
	if err != nil || http.DetectContentType(data) != "image/png" {
		t.Errorf("002.png is not a PNG (err %v)", err)
	}
	last := events[len(events)-1]
	if last.Kind != Converted || last.Previous != "002.jpg" || last.File != "002.png" {
		t.Errorf("last event = %+v, want a conversion of 002.jpg", last)
	}
}

func TestRunReportsUnconvertible(t *testing.T) {
	srv := newSite(t)
	j := NewStatic(Options{OutputDir: t.TempDir()}, fetch.New(5*time.Second), extract.Options{})
	j.Convert = func(context.Context, []byte, string) ([]byte, error) { return nil, fmt.Errorf("no converter") }
	res, err := j.Run(context.Background(), []string{srv.URL + "/mixed.html"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.NotConverted) != 1 || res.NotConverted[0].URL != "002.jpg" {
		t.Errorf("NotConverted = %+v", res.NotConverted)
	}
	if res.Saved[1] != "002.jpg" {
		t.Errorf("Saved = %q, want the original file kept", res.Saved)
	}
}

func TestRunWidensNumbersPast999(t *testing.T) {
	srv := newSite(t)
	dir := t.TempDir()
	for _, name := range []string{"998.png", "005_note.png", "cover.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res, _ := run(t, srv, Options{OutputDir: dir}, "/ch2.html")
	want := []string{"0999.png", "1000.png", "1001.png"}
	if !reflect.DeepEqual(res.Saved, want) {
		t.Errorf("Saved = %q, want %q", res.Saved, want)
	}
	wantDir := []string{"005_note.png", "0998.png", "0999.png", "1000.png", "1001.png", "cover.png"}
	if got := listDir(t, dir); !reflect.DeepEqual(got, wantDir) {
		t.Errorf("folder = %q, want %q", got, wantDir)
	}
}

// TestRunLimitsLookahead stalls the first image and checks that later
// downloads stop starting once they are lookahead images ahead.
func TestRunLimitsLookahead(t *testing.T) {
	const n = 40
	page := pngOf(10, 10)
	urls := make([]string, n)
	for i := range urls {
		urls[i] = fmt.Sprintf("https://img.test/%02d.png", i)
	}
	release := make(chan struct{})
	var mu sync.Mutex
	started := 0
	j := &Job{
		Opts:     Options{OutputDir: t.TempDir()},
		Discover: func(context.Context, string) ([]string, error) { return urls, nil },
		Fetch: func(ctx context.Context, u, _ string) (fetch.Image, error) {
			mu.Lock()
			started++
			mu.Unlock()
			if u == urls[0] {
				<-release
			}
			return fetch.Image{Data: page, ContentType: "image/png"}, nil
		},
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		mu.Lock()
		stalled := started
		mu.Unlock()
		if stalled > lookahead || stalled >= n {
			t.Errorf("%d of %d downloads started while the first was stalled, want at most %d", stalled, n, lookahead)
		}
		close(release)
	}()
	res, err := j.Run(context.Background(), []string{"https://site.test/ch1"})
	if err != nil || len(res.Saved) != n {
		t.Fatalf("saved %d, err %v; want all %d", len(res.Saved), err, n)
	}
}

func TestRunConvertsManyInParallel(t *testing.T) {
	// Pages alternate PNG and JPG, with PNG the more common type.
	const n = 21
	urls := make([]string, n)
	for i := range urls {
		urls[i] = fmt.Sprintf("https://img.test/%02d", i)
	}
	dir := t.TempDir()
	j := &Job{
		Opts:     Options{OutputDir: dir},
		Discover: func(context.Context, string) ([]string, error) { return urls, nil },
		Fetch: func(_ context.Context, u, _ string) (fetch.Image, error) {
			if slices.Index(urls, u)%2 == 0 {
				return fetch.Image{Data: pngOf(30, 40), ContentType: "image/png"}, nil
			}
			return fetch.Image{Data: jpegOf(30, 40), ContentType: "image/jpeg"}, nil
		},
		Convert: func(_ context.Context, data []byte, ext string) ([]byte, error) {
			return convert.To(data, ext)
		},
	}
	res, err := j.Run(context.Background(), []string{"https://site.test/ch1"})
	if err != nil || len(res.NotConverted) != 0 {
		t.Fatalf("err %v, not converted %v", err, res.NotConverted)
	}
	for i, name := range res.Saved {
		if want := fmt.Sprintf("%03d.png", i+1); name != want {
			t.Errorf("Saved[%d] = %q, want %q", i, name, want)
		}
	}
	if got := listDir(t, dir); len(got) != n || got[n-1] != fmt.Sprintf("%03d.png", n) {
		t.Errorf("folder = %q", got)
	}
}

func TestRunCancelDuringUnify(t *testing.T) {
	srv := newSite(t)
	ctx, cancel := context.WithCancel(context.Background())
	j := NewStatic(Options{OutputDir: t.TempDir()}, fetch.New(5*time.Second), extract.Options{})
	j.Convert = func(ctx context.Context, data []byte, ext string) ([]byte, error) {
		cancel()
		return nil, ctx.Err()
	}
	res, err := j.Run(ctx, []string{srv.URL + "/mixed.html"})
	if err != context.Canceled {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(res.NotConverted) != 0 {
		t.Errorf("NotConverted = %+v, want empty on cancel", res.NotConverted)
	}
}

func TestUnifyDirRespectsCancel(t *testing.T) {
	dir := t.TempDir()
	total := max(100, runtime.NumCPU()*4)
	saved := make([]string, total)
	savedIdx := make([]int, total)
	jpgBytes := jpegOf(8, 8)
	for i := range total {
		name := fmt.Sprintf("%03d.jpg", i+1)
		if err := os.WriteFile(filepath.Join(dir, name), jpgBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		saved[i] = name
		savedIdx[i] = i
	}

	ctx, cancel := context.WithCancel(context.Background())
	var calls atomic.Int32
	var once sync.Once
	pngBytes := pngOf(8, 8)

	j := &Job{
		Convert: func(_ context.Context, _ []byte, _ string) ([]byte, error) {
			calls.Add(1)
			once.Do(cancel)
			// Return valid bytes even on the cancelling call to verify convertFile
			// checks ctx.Err() before writeFile.
			return pngBytes, nil
		},
	}
	dr := &dirRun{
		dir:      dir,
		saved:    saved,
		savedIdx: savedIdx,
	}
	res := &Result{Saved: slices.Clone(saved)}

	done := make(chan struct{})
	go func() {
		j.unifyDir(ctx, dr, "png", res)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("unifyDir did not stop promptly after context cancellation")
	}

	if got := int(calls.Load()); got > runtime.NumCPU() {
		t.Errorf("Convert called %d times after cancel, want <= %d (NumCPU)", got, runtime.NumCPU())
	}
	if len(res.NotConverted) != 0 {
		t.Errorf("NotConverted = %+v, want empty on cancel", res.NotConverted)
	}
	for _, name := range listDir(t, dir) {
		if strings.HasSuffix(name, ".png") {
			t.Errorf("unexpected converted file %q written after cancel", name)
		}
	}
	if gotFiles := len(listDir(t, dir)); gotFiles != total {
		t.Errorf("dir has %d files, want all %d original files intact", gotFiles, total)
	}
}

func TestRunNestedFoldersTargetFormatPackCBZAndProgress(t *testing.T) {
	srv := newSite(t)
	root := t.TempDir()
	var progress [][2]int
	j := &Job{
		Opts: Options{
			OutputDir:    root,
			FolderMode:   "nested",
			TargetFormat: "jpg",
			PackCBZ:      true,
		},
		Discover: func(ctx context.Context, pageURL string) ([]string, error) {
			sites.ReportProgress(ctx, 1, 2)
			sites.ReportProgress(ctx, 2, 2)
			if strings.HasSuffix(pageURL, "ch1") {
				return []string{srv.URL + "/img/p3.png"}, nil
			}
			return []string{srv.URL + "/img/p3.png", srv.URL + "/img/photo.jpg"}, nil
		},
		Title: func(pageURL string) string {
			if strings.HasSuffix(pageURL, "ch1") {
				return "Young Maid Sisters - Chapter 1 | MangaFire"
			}
			return "Young Maid Sisters - Volume 1 | MangaFire"
		},
		Fetch: fetch.New(5 * time.Second).Image,
		Convert: func(_ context.Context, data []byte, ext string) ([]byte, error) {
			return convert.To(data, ext)
		},
		OnEvent: func(ev Event) {
			if ev.Kind == Discovering && ev.Total > 0 {
				progress = append(progress, [2]int{ev.Done, ev.Total})
			}
		},
	}

	res, err := j.Run(context.Background(), []string{"https://mangafire.to/ch1", "https://mangafire.to/vol1"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(progress) != 4 || progress[0] != [2]int{1, 2} || progress[3] != [2]int{2, 2} {
		t.Errorf("progress = %v", progress)
	}

	chDir := filepath.Join(root, "Young Maid Sisters", "Chapter 1")
	volDir := filepath.Join(root, "Young Maid Sisters", "Volume 1")
	if got := listDir(t, chDir); !reflect.DeepEqual(got, []string{"001.jpg"}) {
		t.Errorf("ch1 dir = %q, want [001.jpg]", got)
	}
	if got := listDir(t, volDir); !reflect.DeepEqual(got, []string{"001.jpg", "002.jpg"}) {
		t.Errorf("vol1 dir = %q, want [001.jpg 002.jpg]", got)
	}
	if wantDirs := []string{chDir, volDir}; !reflect.DeepEqual(res.OutputDirs, wantDirs) {
		t.Errorf("OutputDirs = %q, want %q", res.OutputDirs, wantDirs)
	}
	wantArchives := []string{
		filepath.Join(root, "Young Maid Sisters", "Young Maid Sisters - Chapter 1.cbz"),
		filepath.Join(root, "Young Maid Sisters", "Young Maid Sisters - Volume 1.cbz"),
	}
	if !reflect.DeepEqual(res.Archives, wantArchives) {
		t.Errorf("Archives = %q, want %q", res.Archives, wantArchives)
	}
	for _, a := range res.Archives {
		if _, err := os.Stat(a); err != nil {
			t.Errorf("missing archive %s: %v", a, err)
		}
	}
}

func TestRunDedupResumeWithConversionAndCancel(t *testing.T) {
	dir := t.TempDir()
	img1 := pngOf(40, 60)
	img2 := pngOf(42, 62)
	img3 := pngOf(44, 64)

	runWithDedup := func(ctx context.Context, urls []string, fetchFn Fetcher) (Result, error) {
		j := &Job{
			Opts:           Options{OutputDir: dir, TargetFormat: "jpg", Workers: 1},
			Discover:       func(context.Context, string) ([]string, error) { return urls, nil },
			Fetch:          fetchFn,
			Convert:        func(_ context.Context, data []byte, ext string) ([]byte, error) { return convert.To(data, ext) },
			ExistingHashes: dedup.ExistingHashes,
			RecordHashes:   dedup.RecordHashes,
		}
		return j.Run(ctx, []string{"https://site.test/ch1"})
	}

	// First run cancels after saving img1.
	ctx, cancel := context.WithCancel(context.Background())
	res1, err1 := runWithDedup(ctx, []string{"u1", "u2"}, func(_ context.Context, u, _ string) (fetch.Image, error) {
		if u == "u2" {
			cancel()
			return fetch.Image{}, context.Canceled
		}
		return fetch.Image{Data: img1, ContentType: "image/png"}, nil
	})
	if err1 != context.Canceled || len(res1.Saved) != 1 {
		t.Fatalf("cancelled run: saved=%v err=%v", res1.Saved, err1)
	}

	// Second run completes with img1 (already saved), img2, and img3, converting to jpg.
	res2, err2 := runWithDedup(context.Background(), []string{"u1", "u2", "u3"}, func(_ context.Context, u, _ string) (fetch.Image, error) {
		switch u {
		case "u1":
			return fetch.Image{Data: img1, ContentType: "image/png"}, nil
		case "u2":
			return fetch.Image{Data: img2, ContentType: "image/png"}, nil
		default:
			return fetch.Image{Data: img3, ContentType: "image/png"}, nil
		}
	})
	if err2 != nil {
		t.Fatalf("second run: %v", err2)
	}
	if len(res2.Skipped) != 1 || res2.Skipped[0].Reason != "already saved in folder" {
		t.Errorf("Skipped = %+v, want u1 skipped as already saved", res2.Skipped)
	}
	if !reflect.DeepEqual(res2.Saved, []string{"002.jpg", "003.jpg"}) {
		t.Errorf("Saved = %q, want [002.jpg 003.jpg]", res2.Saved)
	}

	// Third run skips all 3 even though files on disk were converted to jpg.
	res3, err3 := runWithDedup(context.Background(), []string{"u1", "u2", "u3"}, func(_ context.Context, u, _ string) (fetch.Image, error) {
		switch u {
		case "u1":
			return fetch.Image{Data: img1, ContentType: "image/png"}, nil
		case "u2":
			return fetch.Image{Data: img2, ContentType: "image/png"}, nil
		default:
			return fetch.Image{Data: img3, ContentType: "image/png"}, nil
		}
	})
	if err3 != nil {
		t.Fatalf("third run: %v", err3)
	}
	if len(res3.Saved) != 0 || len(res3.Skipped) != 3 {
		t.Errorf("third run saved=%q skipped=%d, want 0 saved and 3 skipped", res3.Saved, len(res3.Skipped))
	}
}

// chapterSite is a site whose pages all show the same chapter title. Each page
// has two images of its own; the pages listed in broken fail to download.
type chapterSite struct {
	root   string
	title  string
	broken map[string]bool
}

func (s *chapterSite) run(t *testing.T, opts Options, pages ...string) Result {
	t.Helper()
	opts.OutputDir = s.root
	opts.Workers = 1
	j := &Job{
		Opts: opts,
		Discover: func(_ context.Context, pageURL string) ([]string, error) {
			key := naming.LinkKey(pageURL)
			return []string{key + "#1", key + "#2"}, nil
		},
		Title: func(string) string { return s.title },
		Fetch: func(_ context.Context, u, referer string) (fetch.Image, error) {
			if s.broken[referer] {
				return fetch.Image{}, errors.New("HTTP 404")
			}
			// The text after the image makes each one's hash different.
			return fetch.Image{Data: append(pngOf(4, 4), u...), ContentType: "image/png"}, nil
		},
		ExistingHashes: dedup.ExistingHashes,
		RecordHashes:   dedup.RecordHashes,
		FolderSource:   dedup.FolderSource,
		RecordSource:   dedup.RecordSource,
	}
	res, err := j.Run(context.Background(), pages)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res
}

// tree lists the folders below root with their number of images, as in
// "One Piece/Chapter 1202: 2".
func (s *chapterSite) tree(t *testing.T) []string {
	t.Helper()
	got := []string{}
	err := filepath.WalkDir(s.root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() || path == s.root {
			return err
		}
		images, _ := filepath.Glob(filepath.Join(strings.ReplaceAll(path, "[", "[[]"), "*.png"))
		rel, _ := filepath.Rel(s.root, path)
		got = append(got, fmt.Sprintf("%s: %d", filepath.ToSlash(rel), len(images)))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (s *chapterSite) wantTree(t *testing.T, want ...string) {
	t.Helper()
	if got := s.tree(t); !slices.Equal(got, want) {
		t.Errorf("folders = %q, want %q", got, want)
	}
}

const (
	linkEN = "https://mangafire.to/title/x-one-piece/chapter/en1"
	linkJA = "https://mangafire.to/title/x-one-piece/chapter/ja1"
)

func TestNestedVersionsGetTheirOwnFolders(t *testing.T) {
	s := &chapterSite{root: t.TempDir(), title: "One Piece - Chapter 1202"}
	opts := Options{FolderMode: "nested", Versions: map[string]string{linkJA: "JA"}}
	want := []string{"One Piece: 0", "One Piece/Chapter 1202: 2", "One Piece/Chapter 1202 [JA]: 2"}
	s.run(t, opts, linkEN, linkJA)
	s.wantTree(t, want...)

	// Running again finds every page saved.
	if res := s.run(t, opts, linkJA, linkEN); len(res.Saved) != 0 || len(res.Skipped) != 4 {
		t.Errorf("second run saved %q, skipped %d; want all 4 skipped", res.Saved, len(res.Skipped))
	}
	s.wantTree(t, want...)
}

func TestNestedPastedLinksToOneChapter(t *testing.T) {
	want := []string{"One Piece: 0", "One Piece/Chapter 1202: 2", "One Piece/Chapter 1202 [ja1]: 2"}
	nested := Options{FolderMode: "nested"}

	t.Run("one run", func(t *testing.T) {
		s := &chapterSite{root: t.TempDir(), title: "One Piece - Chapter 1202"}
		s.run(t, nested, linkEN, linkJA, linkEN)
		s.wantTree(t, want...)
	})
	t.Run("two runs", func(t *testing.T) {
		s := &chapterSite{root: t.TempDir(), title: "One Piece - Chapter 1202"}
		s.run(t, nested, linkEN)
		s.run(t, nested, linkJA)
		s.wantTree(t, want...)

		// Each link keeps its folder, even once the plain name is free again.
		if err := os.RemoveAll(filepath.Join(s.root, "One Piece", "Chapter 1202")); err != nil {
			t.Fatal(err)
		}
		if res := s.run(t, nested, linkJA); len(res.Saved) != 0 {
			t.Errorf("saved %q again", res.Saved)
		}
		s.run(t, nested, linkEN)
		s.wantTree(t, want...)
	})
	t.Run("same tag", func(t *testing.T) {
		s := &chapterSite{root: t.TempDir(), title: "One Piece - Chapter 1202"}
		opts := Options{FolderMode: "nested", Versions: map[string]string{linkEN: "JA", linkJA: "JA"}}
		s.run(t, opts, linkEN, linkJA)
		s.wantTree(t, "One Piece: 0", "One Piece/Chapter 1202 [JA ja1]: 2", "One Piece/Chapter 1202 [JA]: 2")
	})
	t.Run("same id", func(t *testing.T) {
		s := &chapterSite{root: t.TempDir(), title: "One Piece - Chapter 1"}
		pages := []string{"https://s.test/x/en/chapter-1", "https://s.test/x/ja/chapter-1", "https://s.test/x/fr/chapter-1"}
		s.run(t, nested, pages...)
		if got := s.tree(t); len(got) != 4 {
			t.Fatalf("folders = %q, want three chapter folders", got)
		}
		if res := s.run(t, nested, pages[2], pages[1], pages[0]); len(res.Saved) != 0 {
			t.Errorf("second run saved %q again", res.Saved)
		}
	})
}

func TestNestedSameLinkKeepsItsFolder(t *testing.T) {
	s := &chapterSite{root: t.TempDir(), title: "One Piece - Chapter 1201"}
	s.run(t, Options{FolderMode: "nested"}, "https://comix.to/title/pvry-one-piece/11963002-chapter-1201")
	// The site has moved, and the listing has more versions than before.
	moved := "https://comix.li/title/pvry-one-piece/11963002-chapter-1201/?page=1#top"
	res := s.run(t, Options{FolderMode: "nested", Versions: map[string]string{moved: "TCB Scans"}}, moved)
	if len(res.Saved) != 0 || len(res.Skipped) != 2 {
		t.Errorf("saved %q, skipped %d; want both pages skipped", res.Saved, len(res.Skipped))
	}
	s.wantTree(t, "One Piece: 0", "One Piece/Chapter 1201: 2")

	other := "https://comix.li/title/pvry-one-piece/11963003-chapter-1201"
	s.run(t, Options{FolderMode: "nested"}, other)
	s.wantTree(t, "One Piece: 0", "One Piece/Chapter 1201: 2", "One Piece/Chapter 1201 [11963003]: 2")
}

func TestNestedFolderFromOlderVersion(t *testing.T) {
	nested := Options{FolderMode: "nested"}
	setup := func(t *testing.T) (*chapterSite, string) {
		s := &chapterSite{root: t.TempDir(), title: "One Piece - Chapter 1202"}
		s.run(t, nested, linkEN)
		dir := filepath.Join(s.root, "One Piece", "Chapter 1202")
		if err := os.Remove(filepath.Join(dir, dedup.ManifestName)); err != nil {
			t.Fatal(err)
		}
		return s, dir
	}

	t.Run("resuming claims it", func(t *testing.T) {
		s, dir := setup(t)
		if res := s.run(t, nested, linkEN, linkJA); len(res.Saved) != 2 || len(res.Skipped) != 2 {
			t.Errorf("saved %q, skipped %d; want 2 and 2", res.Saved, len(res.Skipped))
		}
		if got := dedup.FolderSource(dir); got != linkEN {
			t.Errorf("source = %q, want %q", got, linkEN)
		}
		s.wantTree(t, "One Piece: 0", "One Piece/Chapter 1202: 2", "One Piece/Chapter 1202 [ja1]: 2")
	})
	t.Run("a failed link does not claim it", func(t *testing.T) {
		s, dir := setup(t)
		s.broken = map[string]bool{linkJA: true}
		s.run(t, nested, linkJA)
		if got := dedup.FolderSource(dir); got != "" {
			t.Errorf("source = %q, want none", got)
		}
		s.wantTree(t, "One Piece: 0", "One Piece/Chapter 1202: 2")
	})
}

func TestNestedFailedLinkLeavesNothing(t *testing.T) {
	s := &chapterSite{root: t.TempDir(), title: "One Piece - Chapter 1202", broken: map[string]bool{linkEN: true}}
	if res := s.run(t, Options{FolderMode: "nested"}, linkEN); len(res.Failed) != 2 {
		t.Errorf("Failed = %+v, want 2", res.Failed)
	}
	s.wantTree(t)

	// The next link in the run gets the plain name.
	s.run(t, Options{FolderMode: "nested"}, linkEN, linkJA)
	s.wantTree(t, "One Piece: 0", "One Piece/Chapter 1202: 2")

	// A folder that was there before stays.
	s = &chapterSite{root: t.TempDir(), title: "One Piece - Chapter 1202", broken: map[string]bool{linkEN: true}}
	if err := os.MkdirAll(filepath.Join(s.root, "One Piece"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.run(t, Options{FolderMode: "nested"}, linkEN)
	s.wantTree(t, "One Piece: 0")
}

func TestNestedHostileTagStaysInTheSeriesFolder(t *testing.T) {
	s := &chapterSite{root: t.TempDir(), title: "One Piece - Chapter 1202"}
	s.run(t, Options{FolderMode: "nested", Versions: map[string]string{linkEN: `..\..\[x]/` + strings.Repeat("y", 500)}}, linkEN)
	got := s.tree(t)
	if len(got) != 2 || !strings.HasPrefix(got[1], "One Piece/Chapter 1202 [.. .. (x) yyy") || !strings.HasSuffix(got[1], "y]: 2") {
		t.Errorf("folders = %q", got)
	}
}

func TestVersionsOutsideNestedChapterFolders(t *testing.T) {
	versions := map[string]string{linkEN: "EN Official", linkJA: "JA"}
	for _, tt := range []struct {
		name, mode, title string
		dir               string
	}{
		{"series", "series", "One Piece - Chapter 1202", "One Piece"},
		{"none", "none", "One Piece - Chapter 1202", ""},
		{"default", "", "One Piece - Chapter 1202", ""},
		// Without a chapter name the pages go to the series folder.
		{"nested without a chapter", "nested", "One Piece", "One Piece"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := &chapterSite{root: t.TempDir(), title: tt.title}
			res := s.run(t, Options{FolderMode: tt.mode, Versions: versions}, linkEN, linkJA)
			if want := []string{"001.png", "002.png", "003.png", "004.png"}; !slices.Equal(res.Saved, want) {
				t.Errorf("Saved = %q, want %q", res.Saved, want)
			}
			dir := filepath.Join(s.root, tt.dir)
			if !slices.Equal(res.OutputDirs, []string{dir}) {
				t.Errorf("OutputDirs = %q, want only %q", res.OutputDirs, dir)
			}
			if got := dedup.FolderSource(dir); got != "" {
				t.Errorf("source = %q, want none", got)
			}
		})
	}
}

func TestNestedWithoutFolderSource(t *testing.T) {
	root := t.TempDir()
	j := &Job{
		Opts:     Options{OutputDir: root, FolderMode: "nested", Versions: map[string]string{"https://s.test/c": "JA"}},
		Discover: func(_ context.Context, page string) ([]string, error) { return []string{page + "#1"}, nil },
		Title:    func(string) string { return "One Piece - Chapter 1" },
		Fetch: func(context.Context, string, string) (fetch.Image, error) {
			return fetch.Image{Data: pngOf(4, 4), ContentType: "image/png"}, nil
		},
	}
	res, err := j.Run(context.Background(), []string{"https://s.test/a", "https://s.test/b", "https://s.test/c"})
	if err != nil {
		t.Fatal(err)
	}
	// Links share the folder as before, and tags still apply.
	want := []string{filepath.Join(root, "One Piece", "Chapter 1"), filepath.Join(root, "One Piece", "Chapter 1 [JA]")}
	if !slices.Equal(res.OutputDirs, want) {
		t.Errorf("OutputDirs = %q, want %q", res.OutputDirs, want)
	}
}
