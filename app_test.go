package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/settings"
)

func TestNormalizeURLs(t *testing.T) {
	got, err := normalizeURLs([]string{
		"  https://comix.li/title/x/1-chapter-1 ",
		"",
		"mangafire.to/title/y/volume/2",
		"http://example.com/page",
	})
	want := []string{
		"https://comix.li/title/x/1-chapter-1",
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

func TestShutdownCancelsAndWaits(t *testing.T) {
	a := NewApp()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	cleaned := false

	a.mu.Lock()
	a.cancel = cancel
	a.done = done
	a.mu.Unlock()

	go func() {
		<-ctx.Done()
		time.Sleep(30 * time.Millisecond)
		cleaned = true
		close(done)
	}()

	a.shutdown(context.Background())
	if !cleaned {
		t.Error("shutdown returned before cleanup finished")
	}
}

func TestShutdownRespectsTimeout(t *testing.T) {
	defer func(old time.Duration) { shutdownTimeout = old }(shutdownTimeout)
	shutdownTimeout = 40 * time.Millisecond

	a := NewApp()
	_, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	defer close(done)

	a.mu.Lock()
	a.cancel = cancel
	a.done = done
	a.mu.Unlock()

	start := time.Now()
	a.shutdown(context.Background())
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("shutdown took %v, expected <= timeout", elapsed)
	}
}

func TestStartJobSetsOutputDirImmediately(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	a := NewApp()
	outDir := t.TempDir()
	if err := a.StartJob([]string{srv.URL + "/page"}, JobOptions{OutputDir: outDir}); err != nil {
		t.Fatalf("StartJob: %v", err)
	}
	a.files.mu.Lock()
	gotDir := a.files.dir
	a.files.mu.Unlock()
	if gotDir != outDir {
		t.Errorf("files.dir = %q, want %q", gotDir, outDir)
	}
	a.shutdown(context.Background())
}

func TestAppSettingsRoundTrip(t *testing.T) {
	a := NewApp()
	a.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	a.settings = settings.Default()

	exePath := filepath.Join(t.TempDir(), "brave.exe")
	if err := os.WriteFile(exePath, []byte("exe"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	saved, err := a.SaveSettings(settings.Settings{Workers: 99, BrowserPath: "  " + exePath + "  "})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if saved.Workers != settings.MaxWorkers || saved.BrowserPath != exePath {
		t.Errorf("saved = %+v", saved)
	}
	if got := a.GetSettings(); got != saved {
		t.Errorf("GetSettings = %+v, want %+v", got, saved)
	}
	loaded, err := settings.Load(a.settingsPath)
	if err != nil || loaded != saved {
		t.Errorf("reloaded = %+v, %v; want %+v", loaded, err, saved)
	}
}

func TestAppSaveSettingsRejectsInvalidBrowserPath(t *testing.T) {
	dir := t.TempDir()
	initial := settings.Default()
	for _, bad := range []string{
		`\\server\share\brave.exe`,
		`//server/share/brave.exe`,
		filepath.Join(dir, "missing.exe"),
	} {
		a := NewApp()
		a.settingsPath = filepath.Join(dir, "settings.json")
		a.settings = initial

		if _, err := a.SaveSettings(settings.Settings{Workers: 6, BrowserPath: bad}); err == nil {
			t.Errorf("SaveSettings(%q) = nil, want error", bad)
		}
		if got := a.GetSettings(); got != initial {
			t.Errorf("SaveSettings(%q) mutated settings to %+v, want %+v", bad, got, initial)
		}
		if _, err := os.Stat(a.settingsPath); !os.IsNotExist(err) {
			t.Errorf("SaveSettings(%q) created %s despite error (stat err = %v)", bad, a.settingsPath, err)
		}
	}
}

func TestStartJobRejectsSeriesURL(t *testing.T) {
	for _, seriesURL := range []string{
		"https://mangafire.to/title/82043-bouryoku-banzai",
		"https://comix.li/title/60j9r-one-piece",
	} {
		a := NewApp()
		err := a.StartJob([]string{seriesURL}, JobOptions{OutputDir: t.TempDir()})
		if err == nil {
			t.Fatalf("StartJob(%q) succeeded, want error", seriesURL)
		}
		if !strings.Contains(err.Error(), "Pick") {
			t.Errorf("StartJob(%q) error = %q, want mention of Pick", seriesURL, err.Error())
		}
		a.mu.Lock()
		started := a.cancel != nil
		a.mu.Unlock()
		if started {
			t.Errorf("StartJob(%q) started background job despite error", seriesURL)
		}
	}
}

func TestTrackSeriesCancelsOnlyTheCurrentListing(t *testing.T) {
	a := NewApp()
	first, cancelFirst := context.WithCancel(context.Background())
	endFirst := a.trackSeries(cancelFirst)

	second, cancelSecond := context.WithCancel(context.Background())
	endSecond := a.trackSeries(cancelSecond)
	if first.Err() == nil {
		t.Error("starting a second listing did not cancel the first")
	}

	// The replaced listing ending late must not detach the current one.
	endFirst()
	if second.Err() != nil {
		t.Fatal("ending the first listing cancelled the second")
	}
	a.CancelSeries()
	if second.Err() == nil {
		t.Error("CancelSeries did not cancel the current listing")
	}
	endSecond()
	a.CancelSeries()
}

func TestVersionTags(t *testing.T) {
	queued := []string{
		" mangafire.to/title/x/chapter/abc ",
		"https://comix.li/title/x/1-chapter-1?q=a b",
		"https://comix.li/title/é/2-chapter-1",
	}
	tags := versionTags(map[string]string{
		queued[0]:                  "JA",
		queued[1]:                  "EN Official",
		queued[2]:                  "TCB Scans",
		"ftp://bad.test":           "FR",
		"":                         "DE",
		"https://ok.test/untagged": "",
	})
	pages, err := normalizeURLs(queued)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{pages[0]: "JA", pages[1]: "EN Official", pages[2]: "TCB Scans"}
	if !reflect.DeepEqual(tags, want) {
		t.Errorf("versionTags = %q, want %q", tags, want)
	}
}

func TestStartJobSavesVersionsApart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".png") {
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("\x89PNG\r\n\x1a\n" + r.URL.Path))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>One Piece - Chapter 1202</title><img src="` + r.URL.Path + `.png">`))
	}))
	defer srv.Close()

	a := NewApp()
	root := t.TempDir()
	en, ja, pasted := srv.URL+"/en", srv.URL+"/ja", srv.URL+"/pasted"
	err := a.StartJob([]string{en, ja, pasted}, JobOptions{
		OutputDir:  root,
		FolderMode: "nested",
		Versions:   map[string]string{ja: "JA"},
	})
	if err != nil {
		t.Fatalf("StartJob: %v", err)
	}
	a.mu.Lock()
	done := a.done
	a.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("job did not finish")
		}
	}
	folders, err := a.ListFolders(root)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range folders {
		got = append(got, f.Name)
	}
	chapter := filepath.Join("One Piece", "Chapter 1202")
	if want := []string{chapter, chapter + " [JA]", chapter + " [pasted]"}; !reflect.DeepEqual(got, want) {
		t.Errorf("folders = %q, want %q", got, want)
	}
}
