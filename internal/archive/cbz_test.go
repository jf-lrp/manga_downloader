package archive

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDefaultCBZName(t *testing.T) {
	volRoot := filepath.VolumeName(t.TempDir())
	rootDir := volRoot + string(filepath.Separator)

	tests := []struct {
		name string
		dir  string
		want string
	}{
		{
			name: "nested chapter",
			dir:  filepath.Join("downloads", "Young Maid Sisters", "Chapter 1"),
			want: "Young Maid Sisters - Chapter 1.cbz",
		},
		{
			name: "nested volume lowercase",
			dir:  filepath.Join("downloads", "Young Maid Sisters", "volume 2"),
			want: "Young Maid Sisters - volume 2.cbz",
		},
		{
			name: "nested episode",
			dir:  filepath.Join("downloads", "Bouryoku Banzai", "Episode 3"),
			want: "Bouryoku Banzai - Episode 3.cbz",
		},
		{
			name: "chapter without parent",
			dir:  "Chapter 1",
			want: "Chapter 1.cbz",
		},
		{
			name: "chapter directly under root separator",
			dir:  filepath.Join(rootDir, "Chapter 1"),
			want: "Chapter 1.cbz",
		},
		{
			name: "series folder only",
			dir:  filepath.Join("downloads", "Young Maid Sisters"),
			want: "Young Maid Sisters.cbz",
		},
		{
			name: "dot fallback",
			dir:  ".",
			want: "manga.cbz",
		},
		{
			name: "empty fallback",
			dir:  "",
			want: "manga.cbz",
		},
		{
			name: "reserved device name",
			dir:  filepath.Join("downloads", "CON"),
			want: "_CON.cbz",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DefaultCBZName(tt.dir); got != tt.want {
				t.Errorf("DefaultCBZName(%q) = %q, want %q", tt.dir, got, tt.want)
			}
		})
	}
}

func TestPackCBZ(t *testing.T) {
	root := t.TempDir()
	chapterDir := filepath.Join(root, "Tom & Jerry", "Chapter 1")
	if err := os.MkdirAll(chapterDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Create viewable images out of numeric order, plus non-image files and a subdir.
	imageContents := map[string][]byte{
		"1000.avif": []byte("avif-1000"),
		"002.png":   []byte("png-002"),
		"999.webp":  []byte("webp-999"),
		"001.jpg":   []byte("jpg-001"),
		"1001.JPEG": []byte("jpeg-1001"),
		"1002.gif":  []byte("gif-1002"),
		"1003.bmp":  []byte("bmp-1003"),
	}
	for name, data := range imageContents {
		if err := os.WriteFile(filepath.Join(chapterDir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, skip := range []string{"001.jpg.part", "notes.txt", "ComicInfo.xml", "old.cbz"} {
		if err := os.WriteFile(filepath.Join(chapterDir, skip), []byte("ignored"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(chapterDir, "nested_dir"), 0o755); err != nil {
		t.Fatal(err)
	}

	destPath := filepath.Join(root, "out", "nested", "pack.cbz")
	if err := PackCBZ(chapterDir, destPath); err != nil {
		t.Fatalf("PackCBZ failed: %v", err)
	}

	if _, err := os.Stat(destPath + ".part"); !os.IsNotExist(err) {
		t.Fatalf("expected temp .part file to be removed, stat err = %v", err)
	}

	zr, err := zip.OpenReader(destPath)
	if err != nil {
		t.Fatalf("open zip %q: %v", destPath, err)
	}
	defer zr.Close()

	var gotNames []string
	var comicInfoBytes []byte
	for _, f := range zr.File {
		if f.Method != zip.Store {
			t.Errorf("entry %q compression method = %d, want zip.Store (%d)", f.Name, f.Method, zip.Store)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %q: %v", f.Name, err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read zip entry %q: %v", f.Name, err)
		}

		if f.Name == "ComicInfo.xml" {
			comicInfoBytes = data
			continue
		}
		gotNames = append(gotNames, f.Name)
		wantData, ok := imageContents[f.Name]
		if !ok {
			t.Fatalf("unexpected non-image entry in archive: %q", f.Name)
		}
		if !bytes.Equal(data, wantData) {
			t.Errorf("entry %q contents = %q, want %q", f.Name, data, wantData)
		}
	}

	wantOrder := []string{
		"001.jpg",
		"002.png",
		"999.webp",
		"1000.avif",
		"1001.JPEG",
		"1002.gif",
		"1003.bmp",
	}
	if !slices.Equal(gotNames, wantOrder) {
		t.Errorf("archive image order = %v, want %v", gotNames, wantOrder)
	}

	if len(comicInfoBytes) == 0 {
		t.Fatal("ComicInfo.xml missing from archive")
	}
	if !bytes.HasPrefix(comicInfoBytes, []byte(`<?xml version="1.0" encoding="utf-8"?>`)) {
		t.Errorf("ComicInfo.xml missing expected XML header: %s", comicInfoBytes)
	}

	var parsed struct {
		XMLName   xml.Name `xml:"ComicInfo"`
		Title     string   `xml:"Title"`
		PageCount int      `xml:"PageCount"`
	}
	if err := xml.Unmarshal(comicInfoBytes, &parsed); err != nil {
		t.Fatalf("ComicInfo.xml invalid XML: %v\n%s", err, comicInfoBytes)
	}
	if parsed.Title != "Tom & Jerry - Chapter 1" {
		t.Errorf("ComicInfo Title = %q, want %q", parsed.Title, "Tom & Jerry - Chapter 1")
	}
	if parsed.PageCount != len(wantOrder) {
		t.Errorf("ComicInfo PageCount = %d, want %d", parsed.PageCount, len(wantOrder))
	}
}

func TestPackCBZ_Errors(t *testing.T) {
	emptyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(emptyDir, "readme.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(emptyDir, "001.jpg.part"), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(t.TempDir(), "out.cbz")
	if err := PackCBZ(emptyDir, dest); err == nil {
		t.Fatal("expected error when directory has 0 viewable images, got nil")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("expected no archive created on error, got err=%v", err)
	}

	if err := PackCBZ(filepath.Join(emptyDir, "missing"), dest); err == nil {
		t.Fatal("expected error when directory does not exist, got nil")
	}
}
