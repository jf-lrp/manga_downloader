// Package settings manages persistent application preferences stored on disk.
package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	} else if s.Workers < MinWorkers {
		s.Workers = MinWorkers
	} else if s.Workers > MaxWorkers {
		s.Workers = MaxWorkers
	}
	s.BrowserPath = strings.TrimSpace(s.BrowserPath)
	return s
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
