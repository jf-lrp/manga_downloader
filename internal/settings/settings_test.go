package settings

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDefault(t *testing.T) {
	got := Default()
	if got.Workers != DefaultWorkers {
		t.Errorf("Default().Workers = %d, want %d", got.Workers, DefaultWorkers)
	}
	if got.BrowserPath != "" {
		t.Errorf("Default().BrowserPath = %q, want empty", got.BrowserPath)
	}
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   Settings
		want Settings
	}{
		{
			name: "zero workers defaults",
			in:   Settings{Workers: 0, BrowserPath: "  C:\\browser.exe  "},
			want: Settings{Workers: DefaultWorkers, BrowserPath: "C:\\browser.exe"},
		},
		{
			name: "negative workers defaults",
			in:   Settings{Workers: -2, BrowserPath: "\t"},
			want: Settings{Workers: DefaultWorkers, BrowserPath: ""},
		},
		{
			name: "above max workers clamps",
			in:   Settings{Workers: 99, BrowserPath: "C:\\edge.exe"},
			want: Settings{Workers: MaxWorkers, BrowserPath: "C:\\edge.exe"},
		},
		{
			name: "min and max boundaries preserved",
			in:   Settings{Workers: MinWorkers, BrowserPath: "  /usr/bin/chrome\n"},
			want: Settings{Workers: MinWorkers, BrowserPath: "/usr/bin/chrome"},
		},
		{
			name: "valid workers preserved",
			in:   Settings{Workers: 6},
			want: Settings{Workers: 6},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.in.Normalize()
			if got != tt.want {
				t.Errorf("Normalize() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "settings.json")
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() unexpected error = %v", err)
	}
	if got != Default() {
		t.Errorf("Load() = %+v, want %+v", got, Default())
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "settings.json")

	in := Settings{
		Workers:     99,
		BrowserPath: "  C:\\Program Files\\Brave\\brave.exe  ",
	}
	if err := Save(path, in); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
		t.Errorf("expected temp file %q to not remain, stat err = %v", path+".part", err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := Settings{
		Workers:     MaxWorkers,
		BrowserPath: "C:\\Program Files\\Brave\\brave.exe",
	}
	if got != want {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
}

func TestLoadCorruptJSONFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{not valid json"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	got, err := Load(path)
	if err == nil {
		t.Fatal("Load() expected error for corrupt JSON, got nil")
	}
	if got != Default() {
		t.Errorf("Load() = %+v, want %+v", got, Default())
	}
}

func TestValidateBrowserPath(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "brave.exe")
	if err := os.WriteFile(exePath, []byte("exe"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	txtPath := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(txtPath, []byte("txt"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	for _, valid := range []string{"", "   \t\n ", exePath, "  " + exePath + "  "} {
		if err := ValidateBrowserPath(valid); err != nil {
			t.Errorf("ValidateBrowserPath(%q) unexpected error: %v", valid, err)
		}
	}

	invalid := []string{
		`\\server\share\brave.exe`,
		`//server/share/brave.exe`,
		filepath.Join(dir, "missing.exe"),
		dir,
	}
	if runtime.GOOS == "windows" {
		invalid = append(invalid, txtPath)
	}
	for _, p := range invalid {
		if err := ValidateBrowserPath(p); err == nil {
			t.Errorf("ValidateBrowserPath(%q) = nil, want error", p)
		}
	}
}
