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

func TestListFolders(t *testing.T) {
	root := t.TempDir()
	ch1 := filepath.Join(root, "Young Maid Sisters", "Chapter 1")
	ch2 := filepath.Join(root, "Young Maid Sisters", "Chapter 2")
	ch10 := filepath.Join(root, "Young Maid Sisters", "Chapter 10")
	empty := filepath.Join(root, "Young Maid Sisters", "Empty")
	flat := filepath.Join(root, "One Shot")
	for _, d := range []string{ch1, ch2, ch10, empty, flat} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{
		filepath.Join(ch1, "001.jpg"),
		filepath.Join(ch1, "002.jpg"),
		filepath.Join(ch2, "001.jpg"),
		filepath.Join(ch10, "001.jpg"),
		filepath.Join(flat, "001.png"),
		filepath.Join(empty, "notes.txt"),
	} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := NewApp().ListFolders(root)
	if err != nil {
		t.Fatalf("ListFolders: %v", err)
	}
	want := []FolderEntry{
		{Name: "One Shot", Path: flat, Count: 1},
		{Name: filepath.Join("Young Maid Sisters", "Chapter 1"), Path: ch1, Count: 2},
		{Name: filepath.Join("Young Maid Sisters", "Chapter 2"), Path: ch2, Count: 1},
		{Name: filepath.Join("Young Maid Sisters", "Chapter 10"), Path: ch10, Count: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListFolders = %+v, want %+v", got, want)
	}
}

func TestDeleteAndRenumberImages(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"001.jpg", "002.png", "003.jpg", "004.webp", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	a := NewApp()
	if err := a.DeleteImages(dir, []string{"../secret.jpg"}); err == nil {
		t.Error("expected traversal error")
	}
	if err := a.DeleteImages(dir, []string{"notes.txt"}); err == nil {
		t.Error("expected non-image rejection")
	}
	if err := a.DeleteImages(dir, []string{"001.jpg", "003.jpg"}); err != nil {
		t.Fatalf("DeleteImages: %v", err)
	}

	got, err := a.RenumberImages(dir)
	if err != nil {
		t.Fatalf("RenumberImages: %v", err)
	}
	want := []string{"001.png", "002.webp"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RenumberImages = %q, want %q", got, want)
	}
	data, err := os.ReadFile(filepath.Join(dir, "001.png"))
	if err != nil || string(data) != "002.png" {
		t.Errorf("001.png content = %q, %v; want 002.png", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Errorf("notes.txt should remain untouched: %v", err)
	}
}

func TestIsSafeImageNameRejectsReservedNames(t *testing.T) {
	for _, bad := range []string{"CON.jpg", "nul.png", "COM1.webp", "lpt9.avif"} {
		if isSafeImageName(bad) {
			t.Errorf("isSafeImageName(%q) = true, want false", bad)
		}
	}
	if !isSafeImageName("001.jpg") {
		t.Errorf("isSafeImageName(%q) = false, want true", "001.jpg")
	}
}

func TestServeHTTPRejectsNonRegularFile(t *testing.T) {
	dir := t.TempDir()
	// A directory with an image extension is not a regular file.
	if err := os.Mkdir(filepath.Join(dir, "dir.jpg"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.files.setDir(dir)

	for _, path := range []string{"/files/dir.jpg", "/thumbs/dir.jpg", "/files/CON.jpg"} {
		rec := httptest.NewRecorder()
		a.files.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: code = %d, want 404", path, rec.Code)
		}
	}
}

func TestListFoldersOrdersVersions(t *testing.T) {
	root := t.TempDir()
	want := []string{
		"Chapter 1202", "Chapter 1202 [EN Official]", "Chapter 1202 [JA]",
		"Chapter 1202.5", "Chapter 1202.5 [JA]", "Chapter 1203 [JA]", "Chapter 12020",
	}
	for i, name := range want {
		dir := filepath.Join(root, "One Piece", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "001.jpg"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		want[i] = filepath.Join("One Piece", name)
	}
	folders, err := NewApp().ListFolders(root)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range folders {
		got = append(got, f.Name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListFolders = %q, want %q", got, want)
	}
}
