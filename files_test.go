package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jf-lrp/manga_downloader/internal/thumbs"
)

func TestListImagesAndServe(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Dir(dir)
	for name, body := range map[string]string{
		"002.png":      "png-b",
		"1000.jpg":     "jpg-c",
		"001.webp":     "webp-a",
		"notes.txt":    "text",
		"003.png.part": "partial",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(parent, "secret.png"), []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(filepath.Join(parent, "secret.png")) })

	a := NewApp()
	names, err := a.ListImages(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"001.webp", "002.png", "1000.jpg"}; !reflect.DeepEqual(names, want) {
		t.Errorf("ListImages = %q, want %q", names, want)
	}

	tests := []struct {
		path string
		code int
		body string
	}{
		{"/files/002.png", http.StatusOK, "png-b"},
		{"/files/notes.txt", http.StatusNotFound, ""},
		{"/files/003.png.part", http.StatusNotFound, ""},
		{"/files/..%2Fsecret.png", http.StatusNotFound, ""},
		{"/files/..%5Csecret.png", http.StatusNotFound, ""},
		{"/files/", http.StatusNotFound, ""},
		{"/other/002.png", http.StatusNotFound, ""},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		a.files.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
		if rec.Code != tt.code || (tt.body != "" && rec.Body.String() != tt.body) {
			t.Errorf("%s: %d %q, want %d %q", tt.path, rec.Code, rec.Body.String(), tt.code, tt.body)
		}
	}
}

func TestListImagesMissingFolder(t *testing.T) {
	names, err := NewApp().ListImages(filepath.Join(t.TempDir(), "missing"))
	if err != nil || names == nil || len(names) != 0 {
		t.Errorf("got %q, %v; want an empty list", names, err)
	}
}

func TestServeBeforeListing(t *testing.T) {
	rec := httptest.NewRecorder()
	NewApp().files.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/files/001.png", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("code = %d, want 404", rec.Code)
	}
}

func TestServeThumbnails(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1000, 1500)))
	if err := os.WriteFile(filepath.Join(dir, "001.png"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "002.avif"), []byte("not decodable"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{files: &folderServer{thumbs: thumbs.New(t.TempDir())}}
	if _, err := a.ListImages(dir); err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		a.files.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}

	rec := get("/thumbs/001.png")
	cfg, err := jpeg.DecodeConfig(rec.Body)
	if rec.Code != http.StatusOK || err != nil || cfg.Width != thumbs.Width {
		t.Errorf("thumbnail: %d, %v, width %d", rec.Code, err, cfg.Width)
	}
	if rec := get("/files/001.png"); rec.Body.Len() != buf.Len() {
		t.Errorf("full image: %d bytes, want the original %d", rec.Body.Len(), buf.Len())
	}
	if rec := get("/thumbs/002.avif"); rec.Code != http.StatusOK || rec.Body.String() != "not decodable" {
		t.Errorf("undecodable thumbnail should fall back to the original, got %d %q", rec.Code, rec.Body.String())
	}
	if rec := get("/thumbs/..%5C001.png"); rec.Code != http.StatusNotFound {
		t.Errorf("escaping name: %d, want 404", rec.Code)
	}
}
