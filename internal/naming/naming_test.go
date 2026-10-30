package naming

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestExtFromContentType(t *testing.T) {
	tests := map[string]string{
		"image/jpeg":                 "jpg",
		"image/JPEG; charset=binary": "jpg",
		"image/webp":                 "webp",
		"image/avif":                 "avif",
		"image/svg+xml":              "svg",
		"image/x-unknown":            "",
		"text/html; charset=utf-8":   "",
		"":                           "",
	}
	for in, want := range tests {
		if got := ExtFromContentType(in); got != want {
			t.Errorf("ExtFromContentType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsImage(t *testing.T) {
	tests := map[string]bool{
		"image/png":                true,
		"image/x-unknown":          true,
		"text/html":                false,
		"application/octet-stream": false,
		"garbage;;":                false,
	}
	for in, want := range tests {
		if got := IsImage(in); got != want {
			t.Errorf("IsImage(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestExtFromURL(t *testing.T) {
	tests := map[string]string{
		"https://x.com/a/page.JPEG?w=800": "jpg",
		"https://x.com/a/page.webp#frag":  "webp",
		"https://x.com/a/page.php":        "",
		"https://x.com/a/":                "",
	}
	for in, want := range tests {
		if got := ExtFromURL(in); got != want {
			t.Errorf("ExtFromURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSanitizeStem(t *testing.T) {
	tests := map[string]string{
		"https://cdn.x/ch1/01.jpg":                "01",
		"https://cdn.x/ch1/page%20one%21.png?x=1": "page_one",
		"https://cdn.x/ch1/a:b*c?.webp":           "a_b_c",
		"https://cdn.x/":                          "image",
		"https://cdn.x/....jpg":                   "image",
		"https://cdn.x/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.jpg": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	for in, want := range tests {
		if got := SanitizeStem(in); got != want {
			t.Errorf("SanitizeStem(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPadWidthAndBuildName(t *testing.T) {
	tests := []struct {
		index, last int
		want        string
	}{
		{3, 12, "003_p.jpg"},
		{3, 999, "003_p.jpg"},
		{3, 1000, "0003_p.jpg"},
		{12345, 12345, "12345_p.jpg"},
	}
	for _, tt := range tests {
		if got := BuildName(tt.index, PadWidth(tt.last), "p", "jpg"); got != tt.want {
			t.Errorf("BuildName(%d, last=%d) = %q, want %q", tt.index, tt.last, got, tt.want)
		}
	}
}

func TestNextIndex(t *testing.T) {
	tests := []struct {
		names []string
		want  int
	}{
		{nil, 1},
		{[]string{"cover.jpg", "notes.txt"}, 1},
		{[]string{"001_a.jpg", "014_b.png", "002_c.jpg"}, 15},
		{[]string{"0999_a.jpg", "12_b.jpg"}, 1000},
		{[]string{"7.jpg", "8_x.jpg"}, 9},
	}
	for _, tt := range tests {
		if got := NextIndex(tt.names); got != tt.want {
			t.Errorf("NextIndex(%v) = %d, want %d", tt.names, got, tt.want)
		}
	}
}

func TestNextIndexInDir(t *testing.T) {
	dir := t.TempDir()
	if got, err := NextIndexInDir(filepath.Join(dir, "missing")); err != nil || got != 1 {
		t.Fatalf("missing dir: got %d, %v; want 1, nil", got, err)
	}
	for _, name := range []string{"001_a.jpg", "004_b.jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "099_folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := NextIndexInDir(dir); err != nil || got != 5 {
		t.Fatalf("got %d, %v; want 5, nil", got, err)
	}
}

func TestSortByIndex(t *testing.T) {
	names := []string{"cover.jpg", "1000_d.png", "002_b.png", "999_c.png", "001_a.png", "abc.png"}
	SortByIndex(names)
	want := []string{"001_a.png", "002_b.png", "999_c.png", "1000_d.png", "abc.png", "cover.jpg"}
	if !slices.Equal(names, want) {
		t.Errorf("got %q, want %q", names, want)
	}
}
