package main

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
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

// FolderEntry describes a subfolder containing viewable images.
type FolderEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Count int    `json:"count"`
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

// ListFolders returns subfolders up to two levels below root (e.g.
// "Series\Chapter 1") that directly contain viewable images.
func (a *App) ListFolders(root string) ([]FolderEntry, error) {
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return []FolderEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []FolderEntry{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p1 := filepath.Join(root, e.Name())
		subEntries, err := os.ReadDir(p1)
		if err != nil {
			continue
		}
		directCount := 0
		for _, sub := range subEntries {
			if sub.Type().IsRegular() && isViewable(sub.Name()) {
				directCount++
				continue
			}
			if !sub.IsDir() {
				continue
			}
			p2 := filepath.Join(p1, sub.Name())
			if n := countViewableImages(p2); n > 0 {
				out = append(out, FolderEntry{
					Name:  filepath.Join(e.Name(), sub.Name()),
					Path:  p2,
					Count: n,
				})
			}
		}
		if directCount > 0 {
			out = append(out, FolderEntry{Name: e.Name(), Path: p1, Count: directCount})
		}
	}
	slices.SortStableFunc(out, func(a, b FolderEntry) int {
		return naturalCompare(a.Name, b.Name)
	})
	return out, nil
}

// OpenFolder opens folder in Windows Explorer.
func (a *App) OpenFolder(folder string) error {
	clean := filepath.Clean(folder)
	info, err := os.Stat(clean)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("not a folder")
	}
	return exec.Command("explorer", clean).Start()
}

// DeleteImages removes the named image files from folder.
func (a *App) DeleteImages(folder string, names []string) error {
	for _, name := range names {
		if !isSafeImageName(name) {
			return fmt.Errorf("invalid image name: %q", name)
		}
	}
	for _, name := range names {
		err := os.Remove(filepath.Join(folder, name))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// RenumberImages renames all viewable images in folder to gapless 001.<ext>,
// 002.<ext>, ... order and returns the resulting filenames.
func (a *App) RenumberImages(folder string) ([]string, error) {
	names, err := imageNames(folder)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return []string{}, nil
	}
	width := naming.PadWidth(len(names))
	targets := make([]string, len(names))
	changed := false
	for i, name := range names {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
		targets[i] = naming.BuildName(i+1, width, ext)
		if targets[i] != name {
			changed = true
		}
	}
	if !changed {
		a.files.setDir(folder)
		return names, nil
	}
	tmps := make([]string, len(names))
	for i, name := range names {
		tmp := fmt.Sprintf("__renum_%d_%s", i, name)
		if err := os.Rename(filepath.Join(folder, name), filepath.Join(folder, tmp)); err != nil {
			for j := i - 1; j >= 0; j-- {
				_ = os.Rename(filepath.Join(folder, tmps[j]), filepath.Join(folder, names[j]))
			}
			return nil, err
		}
		tmps[i] = tmp
	}
	for i, tmp := range tmps {
		if err := os.Rename(filepath.Join(folder, tmp), filepath.Join(folder, targets[i])); err != nil {
			return nil, err
		}
	}
	a.files.setDir(folder)
	return targets, nil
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
		if e.Type().IsRegular() && isViewable(e.Name()) {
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
	if !ok || !isSafeImageName(name) {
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
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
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

func isSafeImageName(name string) bool {
	return name != "" && name == filepath.Base(name) && !strings.ContainsAny(name, `/\:`) && isViewable(name) && !naming.IsReservedName(name)
}

func isViewable(name string) bool {
	return viewableExts[strings.ToLower(filepath.Ext(name))]
}

func countViewableImages(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.Type().IsRegular() && isViewable(e.Name()) {
			n++
		}
	}
	return n
}

func naturalCompare(a, b string) int {
	ia, ib := 0, 0
	for ia < len(a) && ib < len(b) {
		da, db := isDigit(a[ia]), isDigit(b[ib])
		if da && db {
			na, ja := scanDigits(a, ia)
			nb, jb := scanDigits(b, ib)
			if na != nb {
				return cmp.Compare(na, nb)
			}
			if ja-ia != jb-ib {
				return cmp.Compare(ja-ia, jb-ib)
			}
			ia, ib = ja, jb
			continue
		}
		ca, cb := toLowerASCII(a[ia]), toLowerASCII(b[ib])
		if ca != cb {
			return cmp.Compare(ca, cb)
		}
		ia++
		ib++
	}
	return cmp.Compare(len(a), len(b))
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func toLowerASCII(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func scanDigits(s string, start int) (int, int) {
	end := start
	for end < len(s) && isDigit(s[end]) {
		end++
	}
	n, err := strconv.Atoi(s[start:end])
	if err != nil {
		return 0, end
	}
	return n, end
}
