package dedup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ManifestName is the hidden per-directory manifest recording pre-conversion image hashes.
const ManifestName = ".manga_downloader.json"

var viewableExts = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".gif":  true,
	".webp": true,
	".avif": true,
	".bmp":  true,
}

type manifestData struct {
	Version int      `json:"version"`
	Hashes  []string `json:"hashes"`
	// Source is the page link the folder's images came from. Manifests from
	// older versions, and folders that take several links, have none.
	Source string `json:"source,omitempty"`
}

// SHA256Hex returns the lowercase hexadecimal SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func isViewable(name string) bool {
	return viewableExts[strings.ToLower(filepath.Ext(name))]
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// loadManifest returns an empty manifest if there is none or it is unreadable.
func loadManifest(manifestPath string) manifestData {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return manifestData{}
	}
	var m manifestData
	if err := json.Unmarshal(data, &m); err != nil {
		return manifestData{}
	}
	return m
}

// FolderSource returns the page link recorded for dir, or "" if there is none
// or dir has no viewable images left, so a stale manifest claims nothing.
func FolderSource(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.Type().IsRegular() && isViewable(e.Name()) {
			return loadManifest(filepath.Join(dir, ManifestName)).Source
		}
	}
	return ""
}

// RecordSource notes in dir's manifest which page link its images came from,
// keeping the recorded hashes.
func RecordSource(dir, link string) error {
	m := loadManifest(filepath.Join(dir, ManifestName))
	if link == "" || m.Source == link {
		return nil
	}
	m.Source = link
	return writeManifest(dir, m)
}

// ExistingHashes returns the set of SHA-256 hex digests for images present in dir
// combined with any hashes recorded in the directory manifest.
// If dir contains no viewable images, any stale manifest is removed and an empty map is returned.
func ExistingHashes(dir string) map[string]bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return map[string]bool{}
	}

	var imageFiles []string
	for _, e := range entries {
		if e.Type().IsRegular() && isViewable(e.Name()) {
			imageFiles = append(imageFiles, e.Name())
		}
	}

	manifestPath := filepath.Join(dir, ManifestName)
	if len(imageFiles) == 0 {
		if _, err := os.Stat(manifestPath); err == nil {
			_ = prepareOverwrite(manifestPath)
			_ = os.Remove(manifestPath)
		}
		return map[string]bool{}
	}

	hashes := make(map[string]bool, len(imageFiles))
	for _, name := range imageFiles {
		h, err := hashFile(filepath.Join(dir, name))
		if err == nil && h != "" {
			hashes[h] = true
		}
	}

	for _, h := range loadManifest(manifestPath).Hashes {
		if h != "" {
			hashes[h] = true
		}
	}

	return hashes
}

// RecordHashes merges hashes into dir's manifest file, sorted and deduplicated,
// keeping the recorded source.
func RecordHashes(dir string, hashes []string) error {
	if len(hashes) == 0 {
		return nil
	}
	m := loadManifest(filepath.Join(dir, ManifestName))
	set := make(map[string]struct{})
	for _, h := range m.Hashes {
		if h != "" {
			set[h] = struct{}{}
		}
	}
	for _, h := range hashes {
		if h != "" {
			set[h] = struct{}{}
		}
	}

	merged := make([]string, 0, len(set))
	for h := range set {
		merged = append(merged, h)
	}
	if len(merged) == 0 {
		return nil
	}
	sort.Strings(merged)
	m.Hashes = merged
	return writeManifest(dir, m)
}

// writeManifest replaces dir's manifest atomically and marks it hidden on
// Windows. The version stays 1: older app versions ignore the source.
func writeManifest(dir string, m manifestData) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	m.Version = 1
	if m.Hashes == nil {
		m.Hashes = []string{}
	}
	payload, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}

	manifestPath := filepath.Join(dir, ManifestName)
	tmp := manifestPath + ".part"
	if err := os.WriteFile(tmp, payload, 0o644); err != nil {
		return err
	}
	if err := prepareOverwrite(manifestPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, manifestPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return hideFile(manifestPath)
}
