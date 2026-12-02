// Package thumbs makes small JPEG previews of saved images and caches them on
// disk, so the viewer's grid does not decode every full-size page.
package thumbs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"golang.org/x/image/draw"

	"github.com/jf-lrp/manga_downloader/internal/convert"
)

const (
	// Width of a thumbnail in pixels; the grid shows tiles about half this
	// wide, so they stay sharp on high-DPI screens.
	Width   = 320
	quality = 80
	// maxAge is how long an unused thumbnail stays in the cache.
	maxAge        = 30 * 24 * time.Hour
	maxCacheBytes = 250 << 20
)

type thumbCall struct {
	done chan struct{}
	path string
	err  error
}

// Cache creates thumbnails in dir and reuses them while the source file is
// unchanged. It is safe for concurrent use.
type Cache struct {
	dir string
	// busy limits how many thumbnails are decoded at once.
	busy     chan struct{}
	maxBytes int64

	mu       sync.Mutex
	inflight map[string]*thumbCall
}

func New(dir string) *Cache {
	return &Cache{
		dir:      dir,
		busy:     make(chan struct{}, runtime.NumCPU()),
		maxBytes: maxCacheBytes,
		inflight: make(map[string]*thumbCall),
	}
}

// Path returns the path of the thumbnail for the image at src, creating it
// if needed. Images Go cannot decode, such as AVIF, return an error wrapping
// convert.ErrUnsupported; callers can show the original instead.
func (c *Cache) Path(src string) (string, error) {
	info, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	k := key(src, info)
	thumb := filepath.Join(c.dir, k+".jpg")
	if _, err := os.Stat(thumb); err == nil {
		// Mark it used so Prune keeps it.
		now := time.Now()
		os.Chtimes(thumb, now, now)
		return thumb, nil
	}

	c.mu.Lock()
	if call, ok := c.inflight[k]; ok {
		c.mu.Unlock()
		<-call.done
		return call.path, call.err
	}
	call := &thumbCall{done: make(chan struct{})}
	if c.inflight == nil {
		c.inflight = make(map[string]*thumbCall)
	}
	c.inflight[k] = call
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.inflight, k)
		c.mu.Unlock()
		close(call.done)
	}()

	call.path, call.err = c.build(src, thumb)
	return call.path, call.err
}

func (c *Cache) build(src, thumb string) (string, error) {
	if _, err := os.Stat(thumb); err == nil {
		now := time.Now()
		os.Chtimes(thumb, now, now)
		return thumb, nil
	}
	c.busy <- struct{}{}
	defer func() { <-c.busy }()
	data, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	out, err := Make(data)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(c.dir, "thumb-*.part")
	if err != nil {
		return "", err
	}
	_, werr := tmp.Write(out)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		return "", fmt.Errorf("write thumbnail: %v %v", werr, cerr)
	}
	if err := os.Rename(tmp.Name(), thumb); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return thumb, nil
}

// Make scales an image to Width pixels wide (never up) and encodes it as
// JPEG, with transparent areas on white.
func Make(data []byte) ([]byte, error) {
	if err := convert.CheckSize(data); err != nil {
		return nil, err
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > Width {
		h = max(1, h*Width/w)
		w = Width
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Prune deletes thumbnails not used for 30 days, then evicts the oldest
// remaining thumbnails if the cache exceeds maxBytes.
func (c *Cache) Prune() {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	type keptFile struct {
		path    string
		modTime time.Time
		size    int64
	}
	var kept []keptFile
	var total int64
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		p := filepath.Join(c.dir, e.Name())
		if info.ModTime().Before(cutoff) {
			os.Remove(p)
			continue
		}
		kept = append(kept, keptFile{path: p, modTime: info.ModTime(), size: info.Size()})
		total += info.Size()
	}
	if c.maxBytes <= 0 || total <= c.maxBytes {
		return
	}
	slices.SortFunc(kept, func(a, b keptFile) int {
		return a.modTime.Compare(b.modTime)
	})
	for _, f := range kept {
		if total <= c.maxBytes {
			break
		}
		if os.Remove(f.path) == nil {
			total -= f.size
		}
	}
}

// key identifies a source file's current contents by path, size and
// modification time, so a replaced file gets a fresh thumbnail.
func key(path string, info os.FileInfo) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d|%d", abs, info.Size(), info.ModTime().UnixNano(), Width))
	return hex.EncodeToString(sum[:16])
}
