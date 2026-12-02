package thumbs

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/convert"
)

func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func size(t *testing.T, path string) (int, int) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("%s is not a JPEG: %v", path, err)
	}
	return cfg.Width, cfg.Height
}

func TestPathScalesAndCaches(t *testing.T) {
	src := filepath.Join(t.TempDir(), "001.png")
	writePNG(t, src, 1129, 1603)
	c := New(t.TempDir())

	thumb, err := c.Path(src)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := size(t, thumb); w != Width || h != 1603*Width/1129 {
		t.Errorf("thumbnail is %dx%d", w, h)
	}

	// A second request reuses the cached file.
	stamp := time.Now().Add(-time.Hour)
	os.Chtimes(thumb, stamp, stamp)
	again, err := c.Path(src)
	if err != nil || again != thumb {
		t.Fatalf("second Path = %q, %v; want the cached %q", again, err, thumb)
	}

	// Replacing the source makes a new thumbnail.
	time.Sleep(10 * time.Millisecond)
	writePNG(t, src, 600, 300)
	fresh, err := c.Path(src)
	if err != nil || fresh == thumb {
		t.Fatalf("after replacing the source got %q, %v", fresh, err)
	}
	if w, h := size(t, fresh); w != Width || h != 160 {
		t.Errorf("new thumbnail is %dx%d", w, h)
	}
}

func TestMakeKeepsSmallImagesSize(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewGray(image.Rect(0, 0, 100, 150)))
	out, err := Make(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := jpeg.DecodeConfig(bytes.NewReader(out))
	if cfg.Width != 100 || cfg.Height != 150 {
		t.Errorf("small image became %dx%d", cfg.Width, cfg.Height)
	}
}

func TestMakeRefusesUnreadable(t *testing.T) {
	if _, err := Make([]byte("\x00\x00\x00\x1cftypavif")); !errors.Is(err, convert.ErrUnsupported) {
		t.Errorf("err = %v, want ErrUnsupported", err)
	}
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	old, recent := filepath.Join(dir, "old.jpg"), filepath.Join(dir, "recent.jpg")
	for _, p := range []string{old, recent} {
		os.WriteFile(p, []byte("x"), 0o644)
	}
	stale := time.Now().Add(-31 * 24 * time.Hour)
	os.Chtimes(old, stale, stale)
	New(dir).Prune()
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("stale thumbnail kept")
	}
	if _, err := os.Stat(recent); err != nil {
		t.Error("recent thumbnail removed")
	}
}

func TestPathDeduplicatesConcurrent(t *testing.T) {
	src := filepath.Join(t.TempDir(), "001.png")
	writePNG(t, src, 800, 1200)
	c := New(t.TempDir())

	const callers = 8
	paths := make([]string, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			paths[i], errs[i] = c.Path(src)
		}()
	}
	wg.Wait()

	for i := range callers {
		if errs[i] != nil {
			t.Fatalf("caller %d err: %v", i, errs[i])
		}
		if paths[i] != paths[0] {
			t.Errorf("caller %d path = %q, want %q", i, paths[i], paths[0])
		}
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil || len(entries) != 1 {
		t.Errorf("cache entries = %d, err = %v; want 1", len(entries), err)
	}
}

func TestPruneEnforcesMaxBytes(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	oldest := filepath.Join(dir, "oldest.jpg")
	middle := filepath.Join(dir, "middle.jpg")
	newest := filepath.Join(dir, "newest.jpg")
	for i, p := range []string{oldest, middle, newest} {
		if err := os.WriteFile(p, bytes.Repeat([]byte("a"), 10), 0o644); err != nil {
			t.Fatal(err)
		}
		stamp := now.Add(time.Duration(i-3) * time.Hour)
		os.Chtimes(p, stamp, stamp)
	}
	c := New(dir)
	c.maxBytes = 15
	c.Prune()

	for _, gone := range []string{oldest, middle} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s should have been evicted", filepath.Base(gone))
		}
	}
	if _, err := os.Stat(newest); err != nil {
		t.Errorf("newest thumbnail removed: %v", err)
	}
}
