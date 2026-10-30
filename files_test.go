package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestListImagesAndServe(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Dir(dir)
	for name, body := range map[string]string{
		"002_b.png":      "png-b",
		"1000_c.jpg":     "jpg-c",
		"001_a.webp":     "webp-a",
		"notes.txt":      "text",
		"003_d.png.part": "partial",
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
	if want := []string{"001_a.webp", "002_b.png", "1000_c.jpg"}; !reflect.DeepEqual(names, want) {
		t.Errorf("ListImages = %q, want %q", names, want)
	}

	tests := []struct {
		path string
		code int
		body string
	}{
		{"/files/002_b.png", http.StatusOK, "png-b"},
		{"/files/notes.txt", http.StatusNotFound, ""},
		{"/files/003_d.png.part", http.StatusNotFound, ""},
		{"/files/..%2Fsecret.png", http.StatusNotFound, ""},
		{"/files/..%5Csecret.png", http.StatusNotFound, ""},
		{"/files/", http.StatusNotFound, ""},
		{"/other/002_b.png", http.StatusNotFound, ""},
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
	NewApp().files.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/files/001_a.png", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("code = %d, want 404", rec.Code)
	}
}
