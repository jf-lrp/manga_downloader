// Package settings manages persistent application preferences stored on disk.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	DefaultWorkers = 4
	MinWorkers     = 1
	MaxWorkers     = 8
)

// Settings holds user-configurable application preferences.
type Settings struct {
	Workers     int    `json:"workers"`
	BrowserPath string `json:"browserPath"`
}

// Default returns the default application settings.
func Default() Settings {
	return Settings{
		Workers: DefaultWorkers,
	}
}

// Normalize clamps worker concurrency to supported bounds and trims whitespace
// from BrowserPath.
func (s Settings) Normalize() Settings {
	if s.Workers <= 0 {
		s.Workers = DefaultWorkers
	} else if s.Workers > MaxWorkers {
		s.Workers = MaxWorkers
	}
	s.BrowserPath = strings.TrimSpace(s.BrowserPath)
	return s
}

// ValidateBrowserPath checks that an optional browser executable path points to
// a local, non-directory file (and ends in .exe on Windows). An empty or
// whitespace-only path is valid and selects automatic browser discovery.
func ValidateBrowserPath(path string) error {
	p := strings.TrimSpace(path)
	if p == "" {
		return nil
	}
	if strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//") {
		return errors.New("browser path cannot be a UNC path")
	}
	info, err := os.Stat(p)
	if err != nil {
		return fmt.Errorf("browser executable not found: %w", err)
	}
	if info.IsDir() {
		return errors.New("browser path must be a file, not a directory")
	}
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(p), ".exe") {
		return errors.New("browser path must be a .exe file")
	}
	return nil
}

// Load reads settings from path, returning normalized defaults if the file
// does not exist or cannot be parsed.
func Load(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Default(), nil
		}
		return Default(), err
	}

	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return Default(), err
	}
	return s.Normalize(), nil
}

// Save normalizes s and atomically writes it as indented JSON to path.
func Save(path string, s Settings) error {
	s = s.Normalize()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp := path + ".part"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
