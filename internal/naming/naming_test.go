package naming

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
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

func TestPadWidthAndBuildName(t *testing.T) {
	tests := []struct {
		index, last int
		want        string
	}{
		{3, 12, "003.jpg"},
		{3, 999, "003.jpg"},
		{3, 1000, "0003.jpg"},
		{12345, 12345, "12345.jpg"},
	}
	for _, tt := range tests {
		if got := BuildName(tt.index, PadWidth(tt.last), "jpg"); got != tt.want {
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
		{[]string{"003.jpg", "008.webp", "005_old-style.jpg"}, 9},
		{[]string{"7.jpg", "8_x.jpg"}, 9},
		{[]string{"v2.jpg", "x_1.jpg", "3x.jpg"}, 1},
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

func TestSafeDirName(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "windows illegal chars and control chars",
			in:   "My<Series>: \"Vol/1\"\\Test|a?*\x00\x1f\x7f\t\nEnd",
			want: "My Series Vol 1 Test a End",
		},
		{
			name: "whitespace collapse and trailing dots",
			in:   "   Young   Maid   Sisters ... .  ",
			want: "Young Maid Sisters",
		},
		{
			name: "only dots and spaces",
			in:   "  ... . ",
			want: "",
		},
		{
			name: "leading dot preserved",
			in:   ".hidden.",
			want: ".hidden",
		},
		{
			name: "reserved CON",
			in:   "CON",
			want: "_CON",
		},
		{
			name: "reserved lowercase com1 with trailing dot",
			in:   "com1.",
			want: "_com1",
		},
		{
			name: "reserved lpt9",
			in:   "LPT9",
			want: "_LPT9",
		},
		{
			name: "reserved NUL",
			in:   "nul",
			want: "_nul",
		},
		{
			name: "reserved CON.1",
			in:   "CON.1",
			want: "_CON.1",
		},
		{
			name: "reserved NUL.0",
			in:   "NUL.0",
			want: "_NUL.0",
		},
		{
			name: "reserved CON truncated across dots",
			in:   "CON" + strings.Repeat(".", 97) + "a",
			want: "_CON",
		},
		{
			name: "reserved long stem with extension stays within max runes",
			in:   "CON." + strings.Repeat("a", 96),
			want: "_CON." + strings.Repeat("a", 95),
		},
		{
			name: "DEL 0x7f stripped",
			in:   "Title\x7fName",
			want: "Title Name",
		},
		{
			name: "non-reserved prefix",
			in:   "CONAN",
			want: "CONAN",
		},
		{
			name: "truncation re-trims trailing spaces and dots",
			in:   strings.Repeat("a", 98) + " .bcde",
			want: strings.Repeat("a", 98),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SafeDirName(tt.in); got != tt.want {
				t.Errorf("SafeDirName(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}

	// Verify 100-rune cap with multi-byte runes.
	longUnicode := strings.Repeat("あ", 120)
	got := SafeDirName(longUnicode)
	if n := utf8.RuneCountInString(got); n != 100 {
		t.Errorf("SafeDirName(120 runes) has %d runes, want 100", n)
	}
}

func TestIsReservedName(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"CON", true},
		{"con", true},
		{"CON.1", true},
		{"NUL.0", true},
		{"com9.txt", true},
		{"lpt1 . ", true},
		{"CONAN", false},
		{"001.jpg", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := IsReservedName(tt.name); got != tt.want {
			t.Errorf("IsReservedName(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestParseChapterTitle(t *testing.T) {
	tests := []struct {
		name       string
		title      string
		pageURL    string
		wantSeries string
		wantUnit   string
	}{
		{
			name:       "mangafire chapter with separator",
			title:      "Young Maid Sisters - Chapter 1 - MangaFire",
			pageURL:    "https://mangafire.to/title/yw8w0-young-maid-sisters/chapter/z55z5mx",
			wantSeries: "Young Maid Sisters",
			wantUnit:   "Chapter 1",
		},
		{
			name:       "mangafire volume pipe suffix",
			title:      "Young Maid Sisters - Vol. 2 | MangaFire",
			pageURL:    "https://mangafire.to/title/yw8w0-young-maid-sisters/volume/abc",
			wantSeries: "Young Maid Sisters",
			wantUnit:   "Volume 2",
		},
		{
			name:       "comix chapter with subtitle and site suffix",
			title:      "Bouryoku Banzai - Ch. 12.5: The Beginning - Comix",
			pageURL:    "https://comix.li/title/2rj2-bouryoku-banzai/2596944-chapter-12.5",
			wantSeries: "Bouryoku Banzai",
			wantUnit:   "Chapter 12.5",
		},
		{
			name:       "comix chapter with middle dot separator",
			title:      "One Piece · Ch.1201",
			pageURL:    "https://comix.li/title/pvry-one-piece/11963002-chapter-1201",
			wantSeries: "One Piece",
			wantUnit:   "Chapter 1201",
		},
		{
			name:       "middle dot before subtitle and site suffix",
			title:      "One Piece · Ch.1201 · Shuri · Comix",
			pageURL:    "",
			wantSeries: "One Piece",
			wantUnit:   "Chapter 1201",
		},
		{
			name:       "comix.li site suffix",
			title:      "One Piece - Ch. 5 - Comix.li",
			pageURL:    "",
			wantSeries: "One Piece",
			wantUnit:   "Chapter 5",
		},
		{
			name:       "middle dot inside series name is kept",
			title:      "Alpha · Beta · Ch.3",
			pageURL:    "",
			wantSeries: "Alpha · Beta",
			wantUnit:   "Chapter 3",
		},
		{
			name:       "read manga online free chained suffix",
			title:      "Young Maid Sisters - Ep. 3 - MangaFire - Read Manga Online Free",
			pageURL:    "",
			wantSeries: "Young Maid Sisters",
			wantUnit:   "Episode 3",
		},
		{
			name:       "read online suffix",
			title:      "Bouryoku Banzai - Chapter 7 | Read Online Free",
			pageURL:    "",
			wantSeries: "Bouryoku Banzai",
			wantUnit:   "Chapter 7",
		},
		{
			name:       "space form fallback",
			title:      "Young Maid Sisters Chapter 4",
			pageURL:    "",
			wantSeries: "Young Maid Sisters",
			wantUnit:   "Chapter 4",
		},
		{
			name:       "space form vol",
			title:      "Young Maid Sisters Vol. 1 - Comix",
			pageURL:    "",
			wantSeries: "Young Maid Sisters",
			wantUnit:   "Volume 1",
		},
		{
			name:       "series with colon and subtitle",
			title:      "Re:Zero - Starting Life in Another World - Chapter 12 - The End",
			pageURL:    "",
			wantSeries: "Re Zero - Starting Life in Another World",
			wantUnit:   "Chapter 12",
		},
		{
			name:       "generic mangafire title falls back to URL",
			title:      "MangaFire - Read Manga Online Free",
			pageURL:    "https://mangafire.to/title/yw8w0-young-maid-sisters/chapter/z55z5mx",
			wantSeries: "Young Maid Sisters",
			wantUnit:   "",
		},
		{
			name:       "empty title falls back to comix URL with unit",
			title:      "",
			pageURL:    "https://comix.li/title/2rj2-bouryoku-banzai/2596944-chapter-1",
			wantSeries: "Bouryoku Banzai",
			wantUnit:   "Chapter 1",
		},
		{
			name:       "generic comix title falls back to URL",
			title:      "Comix",
			pageURL:    "https://comix.li/title/2rj2-bouryoku-banzai/2596944-chapter-1",
			wantSeries: "Bouryoku Banzai",
			wantUnit:   "Chapter 1",
		},
		{
			name:       "standalone unit in title with URL series",
			title:      "Chapter 5 - MangaFire",
			pageURL:    "https://mangafire.to/title/yw8w0-young-maid-sisters/chapter/z55z5mx",
			wantSeries: "Young Maid Sisters",
			wantUnit:   "Chapter 5",
		},
		{
			name:       "URL slug without numeric prefix preserves first word",
			title:      "",
			pageURL:    "https://example.com/manga/one-piece/chapter-1000",
			wantSeries: "One Piece",
			wantUnit:   "Chapter 1000",
		},
		{
			name:       "mangafire read URL with dot id",
			title:      "",
			pageURL:    "https://mangafire.to/read/young-maid-sisters.yw8w0/en/chapter-1",
			wantSeries: "Young Maid Sisters",
			wantUnit:   "Chapter 1",
		},
		{
			name:       "title only without unit or URL unit",
			title:      "Steins;Gate: Zero? - MangaFire",
			pageURL:    "https://mangafire.to/title/abc1-steins-gate-zero",
			wantSeries: "Steins;Gate Zero",
			wantUnit:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotSeries, gotUnit := ParseChapterTitle(tt.title, tt.pageURL)
			if gotSeries != tt.wantSeries || gotUnit != tt.wantUnit {
				t.Errorf("ParseChapterTitle(%q, %q) = (%q, %q), want (%q, %q)",
					tt.title, tt.pageURL, gotSeries, gotUnit, tt.wantSeries, tt.wantUnit)
			}
		})
	}
}

func TestChapterDir(t *testing.T) {
	base := filepath.Join("downloads", "manga")
	title := "Young Maid Sisters - Chapter 1 - MangaFire"
	pageURL := "https://mangafire.to/title/yw8w0-young-maid-sisters/chapter/z55z5mx"

	tests := []struct {
		name    string
		mode    string
		title   string
		pageURL string
		want    string
	}{
		{"empty mode", "", title, pageURL, base},
		{"none mode", "none", title, pageURL, base},
		{"series mode", "series", title, pageURL, filepath.Join(base, "Young Maid Sisters")},
		{"series mode empty", "series", "", "", base},
		{"nested mode both", "nested", title, pageURL, filepath.Join(base, "Young Maid Sisters", "Chapter 1")},
		{"nested mode series only", "nested", "Young Maid Sisters", "", filepath.Join(base, "Young Maid Sisters")},
		{"nested mode unit only", "nested", "Chapter 1", "", filepath.Join(base, "Chapter 1")},
		{"nested mode empty", "nested", "", "", base},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ChapterDir(base, tt.mode, tt.title, tt.pageURL); got != tt.want {
				t.Errorf("ChapterDir(%q, %q, %q, %q) = %q, want %q",
					base, tt.mode, tt.title, tt.pageURL, got, tt.want)
			}
		})
	}
}
