package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jf-lrp/manga_downloader/internal/convert"
	"github.com/jf-lrp/manga_downloader/internal/naming"
	"github.com/jf-lrp/manga_downloader/internal/thumbs"
)

// URL paths the viewer loads full images and grid thumbnails from.
const (
	filesPrefix  = "/files/"
	thumbsPrefix = "/thumbs/"
)

var viewableExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true,
	".webp": true, ".avif": true, ".bmp": true,
}

// folderServer serves images from the folder the viewer shows. It is a
// separate type so Wails does not bind ServeHTTP as a frontend method.
type folderServer struct {
	mu  sync.Mutex
	dir string
	// thumbs makes the grid's previews; nil serves full images instead.
	thumbs *thumbs.Cache
}

func (s *folderServer) setDir(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dir = dir
}

// ListImages returns the image files in folder in numbered order and makes
// folder the one served under /files/. A missing folder has no images.
func (a *App) ListImages(folder string) ([]string, error) {
	names, err := imageNames(folder)
	if err != nil {
		return nil, err
	}
	a.files.setDir(folder)
	return names, nil
}

func imageNames(folder string) ([]string, error) {
	entries, err := os.ReadDir(folder)
	if os.IsNotExist(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, e := range entries {
		if !e.IsDir() && isViewable(e.Name()) {
			names = append(names, e.Name())
		}
	}
	naming.SortByIndex(names)
	return names, nil
}

// ServeHTTP serves /files/<name> and /thumbs/<name> from the folder last
// passed to ListImages. Wails sends it every request the embedded frontend
// assets do not cover. Only plain image file names are served, so nothing
// outside that folder can be reached.
func (s *folderServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutPrefix(r.URL.Path, filesPrefix)
	thumb := false
	if !ok {
		name, ok = strings.CutPrefix(r.URL.Path, thumbsPrefix)
		thumb = ok
	}
	if !ok || name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\:`) || !isViewable(name) {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	dir := s.dir
	s.mu.Unlock()
	if dir == "" {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(dir, name)
	if thumb && s.thumbs != nil {
		switch p, err := s.thumbs.Path(path); {
		case err == nil:
			path = p
		case errors.Is(err, convert.ErrTooLarge):
			// Do not hand an oversized image to the webview to decode.
			http.NotFound(w, r)
			return
		}
		// Otherwise, such as for AVIF, the full image stands in.
	}
	// Files can be replaced in place when a run converts them.
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, path)
}

func isViewable(name string) bool {
	return viewableExts[strings.ToLower(filepath.Ext(name))]
}
