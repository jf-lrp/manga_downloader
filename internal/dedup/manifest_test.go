package dedup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestSHA256Hex(t *testing.T) {
	got := SHA256Hex([]byte("hello"))
	want := "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if got != want {
		t.Fatalf("SHA256Hex = %q, want %q", got, want)
	}
}

func TestExistingHashes_DiskImagesNoManifest(t *testing.T) {
	dir := t.TempDir()

	img1 := []byte("fake-jpg-bytes")
	img2 := []byte("fake-png-bytes")
	if err := os.WriteFile(filepath.Join(dir, "001.JPG"), img1, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "002.png"), img2, 0o644); err != nil {
		t.Fatal(err)
	}
	// Non-viewable file and subdirectory should be ignored.
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ignore"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir.jpg"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := ExistingHashes(dir)
	want := map[string]bool{
		SHA256Hex(img1): true,
		SHA256Hex(img2): true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExistingHashes = %v, want %v", got, want)
	}

	// Non-existent dir returns empty map without error.
	if empty := ExistingHashes(filepath.Join(dir, "missing")); len(empty) != 0 {
		t.Fatalf("expected empty map for missing dir, got %v", empty)
	}
}

func TestRecordHashes_CreatesHiddenManifestOnWindows(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested")

	if err := RecordHashes(dir, nil); err != nil {
		t.Fatalf("RecordHashes(nil) error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ManifestName)); !os.IsNotExist(err) {
		t.Fatalf("expected no manifest for empty hashes, stat err = %v", err)
	}

	h1 := SHA256Hex([]byte("page-1"))
	h2 := SHA256Hex([]byte("page-2"))
	if err := RecordHashes(dir, []string{h2, h1}); err != nil {
		t.Fatalf("RecordHashes error: %v", err)
	}

	manifestPath := filepath.Join(dir, ManifestName)
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("ReadFile(%q) error: %v", manifestPath, err)
	}

	var m manifestData
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("Unmarshal manifest: %v", err)
	}
	if m.Version != 1 {
		t.Fatalf("Version = %d, want 1", m.Version)
	}
	want := []string{h1, h2}
	if h1 > h2 {
		want = []string{h2, h1}
	}
	if !reflect.DeepEqual(m.Hashes, want) {
		t.Fatalf("Hashes = %v, want %v", m.Hashes, want)
	}

	if runtime.GOOS == "windows" && !isHiddenFile(t, manifestPath) {
		t.Fatalf("expected %s to have FILE_ATTRIBUTE_HIDDEN", manifestPath)
	}
}

func TestRecordHashes_OverwritesHiddenAndMergesSortedDeduplicated(t *testing.T) {
	dir := t.TempDir()

	if err := RecordHashes(dir, []string{"bbb", "aaa", ""}); err != nil {
		t.Fatalf("first RecordHashes error: %v", err)
	}
	if err := RecordHashes(dir, []string{"ccc", "aaa", "bbb", ""}); err != nil {
		t.Fatalf("second RecordHashes error: %v", err)
	}

	manifestPath := filepath.Join(dir, ManifestName)
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("ReadFile(%q) error: %v", manifestPath, err)
	}

	var m manifestData
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("Unmarshal manifest: %v", err)
	}
	want := []string{"aaa", "bbb", "ccc"}
	if !reflect.DeepEqual(m.Hashes, want) {
		t.Fatalf("Hashes = %v, want %v", m.Hashes, want)
	}

	if runtime.GOOS == "windows" && !isHiddenFile(t, manifestPath) {
		t.Fatalf("expected %s to remain hidden after overwrite", manifestPath)
	}
}

func TestExistingHashes_RetainsPreConversionHashesAfterWebPReplacement(t *testing.T) {
	dir := t.TempDir()

	rawJPG := []byte("original-jpeg-payload")
	origHash := SHA256Hex(rawJPG)
	if err := RecordHashes(dir, []string{origHash}); err != nil {
		t.Fatalf("RecordHashes error: %v", err)
	}

	// Simulate conversion: .jpg replaced on disk by .webp with different bytes.
	webpBytes := []byte("converted-webp-payload")
	webpHash := SHA256Hex(webpBytes)
	if err := os.WriteFile(filepath.Join(dir, "001.webp"), webpBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	got := ExistingHashes(dir)
	if !got[origHash] {
		t.Fatalf("expected pre-conversion hash %q in ExistingHashes, got %v", origHash, got)
	}
	if !got[webpHash] {
		t.Fatalf("expected converted webp hash %q in ExistingHashes, got %v", webpHash, got)
	}
}

func TestExistingHashes_EmptyImagesRemovesStaleManifest(t *testing.T) {
	dir := t.TempDir()

	imgBytes := []byte("temp-image")
	imgPath := filepath.Join(dir, "001.jpg")
	if err := os.WriteFile(imgPath, imgBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RecordHashes(dir, []string{SHA256Hex(imgBytes)}); err != nil {
		t.Fatalf("RecordHashes error: %v", err)
	}
	// Non-image file remains after user deletes images.
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(imgPath); err != nil {
		t.Fatal(err)
	}

	got := ExistingHashes(dir)
	if len(got) != 0 {
		t.Fatalf("expected empty map when no viewable images remain, got %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, ManifestName)); !os.IsNotExist(err) {
		t.Fatalf("expected stale manifest %s to be removed, stat err = %v", ManifestName, err)
	}
}

func TestExistingHashes_IgnoresCorruptManifest(t *testing.T) {
	dir := t.TempDir()

	imgBytes := []byte("valid-image")
	if err := os.WriteFile(filepath.Join(dir, "001.png"), imgBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte("{corrupt json"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := ExistingHashes(dir)
	want := map[string]bool{SHA256Hex(imgBytes): true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExistingHashes = %v, want %v", got, want)
	}
}

func TestFolderSource(t *testing.T) {
	const link = "https://comix.li/title/pvry-one-piece/11963002-chapter-1201"
	dir := t.TempDir()
	img := []byte("page")
	imgPath := filepath.Join(dir, "001.jpg")
	if err := os.WriteFile(imgPath, img, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := FolderSource(dir); got != "" {
		t.Errorf("no manifest: source = %q, want none", got)
	}

	// A manifest from an older version has hashes but no source.
	old := `{"version": 1, "hashes": ["aaa"]}`
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := FolderSource(dir); got != "" {
		t.Errorf("old manifest: source = %q, want none", got)
	}

	// The source and the hashes are written apart and keep each other.
	if err := RecordSource(dir, link); err != nil {
		t.Fatalf("RecordSource: %v", err)
	}
	if err := RecordHashes(dir, []string{"bbb"}); err != nil {
		t.Fatalf("RecordHashes: %v", err)
	}
	if got := FolderSource(dir); got != link {
		t.Errorf("source = %q, want %q", got, link)
	}
	want := map[string]bool{"aaa": true, "bbb": true, SHA256Hex(img): true}
	if got := ExistingHashes(dir); !reflect.DeepEqual(got, want) {
		t.Errorf("ExistingHashes = %v, want %v", got, want)
	}
	if runtime.GOOS == "windows" && !isHiddenFile(t, filepath.Join(dir, ManifestName)) {
		t.Error("manifest is not hidden")
	}

	// Without images the folder belongs to nobody.
	if err := os.Remove(imgPath); err != nil {
		t.Fatal(err)
	}
	if got := FolderSource(dir); got != "" {
		t.Errorf("no images left: source = %q, want none", got)
	}
	if got := FolderSource(filepath.Join(dir, "missing")); got != "" {
		t.Errorf("missing folder: source = %q, want none", got)
	}
}

func TestRecordHashes_AddsNoSourceField(t *testing.T) {
	dir := t.TempDir()
	if err := RecordHashes(dir, []string{"aaa"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "source") {
		t.Errorf("manifest has a source: %s", data)
	}
}
