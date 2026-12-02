package browser

import (
	"errors"
	"strings"
	"testing"
)

func TestFirstExisting(t *testing.T) {
	installed := map[string]bool{`C:\chrome.exe`: true, `C:\edge-custom.exe`: true}
	exists := func(p string) bool { return installed[p] }

	tests := []struct {
		name  string
		paths []string
		want  string
	}{
		{"prefers earlier entries", []string{`C:\missing.exe`, `C:\edge-custom.exe`, `C:\chrome.exe`}, `C:\edge-custom.exe`},
		{"skips empty entries", []string{"", `C:\chrome.exe`}, `C:\chrome.exe`},
	}
	for _, tt := range tests {
		if got, err := firstExisting(tt.paths, exists); err != nil || got != tt.want {
			t.Errorf("%s: got %q, %v; want %q", tt.name, got, err, tt.want)
		}
	}

	_, err := firstExisting([]string{`C:\missing.exe`}, exists)
	if !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "Edge or Google Chrome") {
		t.Errorf("err = %v, want ErrNotFound naming the browsers", err)
	}
}

func TestCandidatesPreferEdge(t *testing.T) {
	paths := candidates()
	if len(paths) == 0 || !strings.HasSuffix(paths[0], "msedge.exe") {
		t.Fatalf("candidates start with %q, want an Edge path", paths)
	}
}

func TestCandidatesIncludeFallbacks(t *testing.T) {
	paths := candidates()
	if len(paths) == 0 || !strings.HasSuffix(paths[0], "msedge.exe") {
		t.Fatalf("candidates start with %q, want msedge.exe", paths)
	}

	var hasBrave, hasVivaldi bool
	for _, p := range paths {
		if strings.HasSuffix(p, "brave.exe") {
			hasBrave = true
		}
		if strings.HasSuffix(p, "vivaldi.exe") {
			hasVivaldi = true
		}
	}
	if !hasBrave || !hasVivaldi {
		t.Fatalf("candidates missing fallbacks (brave=%v, vivaldi=%v): %v", hasBrave, hasVivaldi, paths)
	}
}

func TestLocateFindsInstalledBrowser(t *testing.T) {
	path, err := Locate()
	if errors.Is(err, ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	if err != nil || !isFile(path) {
		t.Fatalf("Locate = %q, %v", path, err)
	}
	t.Logf("found %s", path)
}
