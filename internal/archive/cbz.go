// Package archive packs downloaded manga chapter image directories into CBZ archives.
package archive

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/naming"
)

var viewableImageExts = map[string]struct{}{
	".jpg":  {},
	".jpeg": {},
	".png":  {},
	".gif":  {},
	".webp": {},
	".avif": {},
	".bmp":  {},
}

var unitPrefixes = []string{"chapter ", "volume ", "episode "}

// DefaultCBZName derives a Windows-safe ".cbz" filename from a chapter directory.
func DefaultCBZName(dir string) string {
	clean := filepath.Clean(dir)
	base := filepath.Base(clean)
	parent := filepath.Base(filepath.Dir(clean))

	lowBase := strings.ToLower(base)
	hasUnitPrefix := false
	for _, p := range unitPrefixes {
		if strings.HasPrefix(lowBase, p) {
			hasUnitPrefix = true
			break
		}
	}

	var rawName string
	if hasUnitPrefix && parent != "" && parent != "." && parent != string(filepath.Separator) {
		rawName = parent + " - " + base
	} else {
		rawName = base
	}

	safe := naming.SafeDirName(rawName)
	if safe == "" {
		return "manga.cbz"
	}
	return safe + ".cbz"
}

// PackCBZ archives all viewable images in dir (sorted by page index) into a
// CBZ archive at destPath using zip.Store (no recompression) and adds a
// ComicInfo.xml metadata entry. It writes atomically via destPath + ".part".
func PackCBZ(dir, destPath string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read dir %q: %w", dir, err)
	}

	var images []fs.DirEntry
	names := make([]string, 0, len(entries))
	byName := make(map[string]fs.DirEntry, len(entries))
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if _, ok := viewableImageExts[ext]; !ok {
			continue
		}
		names = append(names, e.Name())
		byName[e.Name()] = e
	}
	if len(names) == 0 {
		return fmt.Errorf("no viewable images found in %q", dir)
	}

	naming.SortByIndex(names)
	images = make([]fs.DirEntry, len(names))
	for i, name := range names {
		images[i] = byName[name]
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return fmt.Errorf("create destination directory: %w", err)
	}

	tmpPath := destPath + ".part"
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("create temp archive %q: %w", tmpPath, err)
	}

	committed := false
	defer func() {
		if !committed {
			_ = out.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	zw := zip.NewWriter(out)
	for _, entry := range images {
		if err := addStoredFile(zw, filepath.Join(dir, entry.Name()), entry); err != nil {
			_ = zw.Close()
			return err
		}
	}

	if err := addComicInfo(zw, dir, len(images)); err != nil {
		_ = zw.Close()
		return err
	}

	if err := zw.Close(); err != nil {
		return fmt.Errorf("finalize zip: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close archive %q: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf("rename archive to %q: %w", destPath, err)
	}
	committed = true
	return nil
}

func addStoredFile(zw *zip.Writer, path string, entry fs.DirEntry) error {
	info, err := entry.Info()
	if err != nil {
		return fmt.Errorf("stat %q: %w", path, err)
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return fmt.Errorf("zip header for %q: %w", path, err)
	}
	hdr.Name = entry.Name()
	hdr.Method = zip.Store

	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return fmt.Errorf("create zip entry %q: %w", entry.Name(), err)
	}

	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open %q: %w", path, err)
	}
	defer f.Close()

	if _, err := io.Copy(w, f); err != nil {
		return fmt.Errorf("write zip entry %q: %w", entry.Name(), err)
	}
	return nil
}

func addComicInfo(zw *zip.Writer, dir string, pageCount int) error {
	title := strings.TrimSuffix(DefaultCBZName(dir), ".cbz")
	var escaped bytes.Buffer
	if err := xml.EscapeText(&escaped, []byte(title)); err != nil {
		return fmt.Errorf("escape ComicInfo title: %w", err)
	}

	payload := fmt.Sprintf(
		"<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<ComicInfo>\n  <Title>%s</Title>\n  <PageCount>%d</PageCount>\n</ComicInfo>\n",
		escaped.String(), pageCount,
	)

	hdr := &zip.FileHeader{
		Name:     "ComicInfo.xml",
		Method:   zip.Store,
		Modified: time.Now(),
	}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return fmt.Errorf("create ComicInfo.xml: %w", err)
	}
	if _, err := io.WriteString(w, payload); err != nil {
		return fmt.Errorf("write ComicInfo.xml: %w", err)
	}
	return nil
}
