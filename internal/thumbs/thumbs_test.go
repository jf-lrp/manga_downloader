package thumbs

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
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
