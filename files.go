package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/jf-lrp/manga_downloader/internal/naming"
)

// filesPrefix is the URL path the viewer loads images from.
const filesPrefix = "/files/"

var viewableExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true,
	".webp": true, ".avif": true, ".bmp": true,
}

// folderServer serves images from the folder the viewer shows. It is a
// separate type so Wails does not bind ServeHTTP as a frontend method.
type folderServer struct {
	mu  sync.Mutex
	dir string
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

// ServeHTTP serves /files/<name> from the folder last passed to ListImages.
// Wails sends it every request the embedded frontend assets do not cover.
// Only plain image file names are served, so nothing outside that folder
// can be reached.
func (s *folderServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutPrefix(r.URL.Path, filesPrefix)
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
	// Files can be replaced in place when a run converts them.
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepath.Join(dir, name))
}

func isViewable(name string) bool {
	return viewableExts[strings.ToLower(filepath.Ext(name))]
}
