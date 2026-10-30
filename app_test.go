package main

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestNormalizeURLs(t *testing.T) {
	got, err := normalizeURLs([]string{
		"  https://comix.to/title/x/1-chapter-1 ",
		"",
		"mangafire.to/title/y/volume/2",
		"http://example.com/page",
	})
	want := []string{
		"https://comix.to/title/x/1-chapter-1",
		"https://mangafire.to/title/y/volume/2",
		"http://example.com/page",
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

func TestNormalizeURLsRejects(t *testing.T) {
	for _, lines := range [][]string{
		{"", "   "},
		{"ftp://example.com/file"},
		{"https://ok.test/a", "https://"},
	} {
		if got, err := normalizeURLs(lines); err == nil {
			t.Errorf("normalizeURLs(%q) = %q, want an error", lines, got)
		}
	}
}

func TestClosestExistingDir(t *testing.T) {
	dir := t.TempDir()
	if got := closestExistingDir(filepath.Join(dir, "a", "b")); got != dir {
		t.Errorf("got %q, want %q", got, dir)
	}
	if got := closestExistingDir(""); got != "" {
		t.Errorf("empty input: got %q", got)
	}
}
