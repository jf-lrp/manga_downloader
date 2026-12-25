package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/jf-lrp/manga_downloader/internal/archive"
	"github.com/jf-lrp/manga_downloader/internal/browser"
	"github.com/jf-lrp/manga_downloader/internal/dedup"
	"github.com/jf-lrp/manga_downloader/internal/fetch"
	"github.com/jf-lrp/manga_downloader/internal/job"
	"github.com/jf-lrp/manga_downloader/internal/settings"
	"github.com/jf-lrp/manga_downloader/internal/sites"
	"github.com/jf-lrp/manga_downloader/internal/source"
	"github.com/jf-lrp/manga_downloader/internal/thumbs"
)

// Events sent to the frontend while a job runs.
const (
	jobEvent = "job:event"
	jobDone  = "job:done"
	// seriesUpdate carries a SeriesProgress while FetchSeries runs.
	seriesUpdate = "series:update"
)

// seriesTimeout is a last resort for a stuck series listing. Long series have
// hundreds of list pages, and the user can cancel at any time.
const seriesTimeout = 30 * time.Minute

const requestTimeout = 30 * time.Second

// shutdownTimeout bounds how long shutdown waits for a running job and its
// browser to exit. A variable so tests can lower it.
var shutdownTimeout = 5 * time.Second

// JobOptions are the settings the frontend sends with StartJob.
type JobOptions struct {
	OutputDir string   `json:"outputDir"`
	MinKB     int      `json:"minKB"`
	MinWidth  int      `json:"minWidth"`
	MinHeight int      `json:"minHeight"`
	Types     []string `json:"types"`
	// ShowBrowser shows the browser window for pages that need it, so a
	// site's check can be passed by hand.
	ShowBrowser bool `json:"showBrowser"`
	// FolderMode is "nested", "series", or "none" (default "").
	FolderMode string `json:"folderMode"`
	// ConvertWebP converts saved images to WebP (85% quality) to save space.
	ConvertWebP bool `json:"convertWebP"`
	// PackCBZ creates a .cbz archive next to each downloaded folder.
	PackCBZ bool `json:"packCBZ"`
	// Versions maps a link to the tag that sets it apart from other versions
	// of the same chapter, such as "JA" or "EN Official". Only the "nested"
	// folder mode uses it.
	Versions map[string]string `json:"versions"`
}

// SeriesProgress is sent with the series:update event. URL is the address
// FetchSeries was called with.
type SeriesProgress struct {
	URL string `json:"url"`
	sites.SeriesUpdate
}

// JobDone is sent with the job:done event when a job ends.
type JobDone struct {
	Result    job.Result `json:"result"`
	Cancelled bool       `json:"cancelled"`
	Error     string     `json:"error,omitempty"`
}

// App holds the state shared between the Go backend and the frontend.
type App struct {
	ctx context.Context

	mu sync.Mutex
	// cancel stops the running job; nil when no job is running.
	cancel context.CancelFunc
	// done closes after the running job and its browser have finished cleaning up.
	done chan struct{}
	// seriesCancel stops the running FetchSeries; nil when none is running.
	// seriesRun tells the current one from those it replaced.
	seriesCancel context.CancelFunc
	seriesRun    int
	// files serves the viewer's folder under /files/.
	files        *folderServer
	settingsPath string
	settings     settings.Settings
}

func NewApp() *App {
	files := &folderServer{}
	if dir := cacheDir("thumbs"); dir != "" {
		files.thumbs = thumbs.New(dir)
	}
	cfgPath := settingsFilePath()
	cfg := settings.Default()
	if cfgPath != "" {
		if loaded, err := settings.Load(cfgPath); err == nil {
			cfg = loaded
		} else {
			slog.Warn("load settings failed, using defaults", "path", cfgPath, "err", err)
		}
	}
	return &App{files: files, settingsPath: cfgPath, settings: cfg}
}

// startup keeps the Wails context so later methods can call runtime functions.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if a.files.thumbs != nil {
		go a.files.thumbs.Prune()
	}
	if dir := cacheDir("tmp"); dir != "" {
		go cleanStaleSpillDirs(dir)
	}
}

func cleanStaleSpillDirs(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "run-") {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

// DefaultFolder returns the suggested output folder inside Downloads.
func (a *App) DefaultFolder() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "downloaded_images"
	}
	return filepath.Join(home, "Downloads", "downloaded_images")
}

// SupportedSites returns the names of the registered site adapters.
func (a *App) SupportedSites() []string {
	return sites.RegisteredNames()
}

// FetchSeries opens a MangaFire or Comix series URL in the headless browser
// and returns its chapters and/or volumes in ascending order. Items also arrive
// as series:update events as they are found. A new call cancels the previous one.
func (a *App) FetchSeries(rawURL string, showBrowser bool) (sites.SeriesInfo, error) {
	pages, err := normalizeURLs([]string{rawURL})
	if err != nil {
		return sites.SeriesInfo{}, err
	}
	pageURL := pages[0]
	if !sites.IsSeriesURL(pageURL) {
		return sites.SeriesInfo{}, errors.New("not a supported MangaFire or Comix series URL")
	}

	a.mu.Lock()
	cfg := a.settings
	a.mu.Unlock()

	parentCtx := a.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(parentCtx, seriesTimeout)
	defer a.trackSeries(cancel)()
	ctx = sites.WithSeriesUpdates(ctx, func(u sites.SeriesUpdate) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, seriesUpdate, SeriesProgress{URL: rawURL, SeriesUpdate: u})
		}
	})

	slog.Info("fetching series chapters", "url", pageURL, "visible", showBrowser)
	src := source.New(fetch.New(requestTimeout), source.Options{
		Browser: browser.Options{
			ExecPath:   cfg.BrowserPath,
			Visible:    showBrowser,
			ProfileDir: browserProfileDir(),
		},
	})
	defer src.Close()

	info, err := src.ListSeries(ctx, pageURL)
	if err != nil {
		slog.Warn("fetch series failed", "url", pageURL, "err", err)
		return sites.SeriesInfo{}, err
	}
	slog.Info("fetched series chapters", "url", pageURL, "chapters", len(info.Chapters), "volumes", len(info.Volumes), "warning", info.Warning)
	return info, nil
}

// trackSeries makes cancel the one CancelSeries calls, after stopping any
// earlier listing. The returned function ends the tracking and calls cancel.
func (a *App) trackSeries(cancel context.CancelFunc) func() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.seriesCancel != nil {
		a.seriesCancel()
	}
	a.seriesRun++
	run := a.seriesRun
	a.seriesCancel = cancel
	return func() {
		cancel()
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.seriesRun == run {
			a.seriesCancel = nil
		}
	}
}

// CancelSeries stops the running FetchSeries, if any.
func (a *App) CancelSeries() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.seriesCancel != nil {
		a.seriesCancel()
	}
}

// PickFolder opens the native folder dialog at the closest existing folder to
// current. It returns "" if the user cancels.
func (a *App) PickFolder(current string) (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title:                "Choose where to save images",
		DefaultDirectory:     closestExistingDir(current),
		CanCreateDirectories: true,
	})
}

// GetSettings returns the current application settings.
func (a *App) GetSettings() settings.Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings
}

// SaveSettings normalizes and persists s to disk.
func (a *App) SaveSettings(s settings.Settings) (settings.Settings, error) {
	norm := s.Normalize()
	if err := settings.ValidateBrowserPath(norm.BrowserPath); err != nil {
		return norm, err
	}
	a.mu.Lock()
	path := a.settingsPath
	a.settings = norm
	a.mu.Unlock()
	if path != "" {
		if err := settings.Save(path, norm); err != nil {
			return norm, err
		}
	}
	return norm, nil
}

// PickBrowser opens a file dialog to choose a Chromium-based browser executable.
func (a *App) PickBrowser() (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   "Choose browser executable",
		Filters: []runtime.FileFilter{{DisplayName: "Executable files (*.exe)", Pattern: "*.exe"}},
	})
}

// OpenLogsFolder opens the app's logs directory in Windows Explorer.
func (a *App) OpenLogsFolder() error {
	dir := cacheDir("logs")
	if dir == "" {
		return errors.New("logs folder is unavailable")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return a.OpenFolder(dir)
}

// ExportCBZ packs the viewable images in folder into a CBZ archive chosen by
// the user via SaveFileDialog. Returns "" if the user cancels.
func (a *App) ExportCBZ(folder string) (string, error) {
	names, err := imageNames(folder)
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", errors.New("no images to export in this folder")
	}
	clean := filepath.Clean(folder)
	dest, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:            "Save CBZ archive",
		DefaultDirectory: closestExistingDir(filepath.Dir(clean)),
		DefaultFilename:  archive.DefaultCBZName(clean),
		Filters:          []runtime.FileFilter{{DisplayName: "CBZ Archives (*.cbz)", Pattern: "*.cbz"}},
	})
	if err != nil || dest == "" {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(dest), ".cbz") {
		dest += ".cbz"
	}
	if err := archive.PackCBZ(clean, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// StartJob starts downloading urls in the background. Progress arrives as
// job:event events and the summary as a job:done event.
func (a *App) StartJob(urls []string, opts JobOptions) error {
	pages, err := normalizeURLs(urls)
	if err != nil {
		return err
	}
	for _, p := range pages {
		if sites.IsSeriesURL(p) {
			return fmt.Errorf("series URL cannot be downloaded directly (%s) — click Pick… to choose chapters or volumes", p)
		}
	}
	if strings.TrimSpace(opts.OutputDir) == "" {
		return errors.New("choose a folder to save to")
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		return errors.New("a download is already running")
	}
	cfg := a.settings
	a.files.setDir(opts.OutputDir)
	parentCtx := a.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(parentCtx)
	done := make(chan struct{})
	a.cancel = cancel
	a.done = done

	src := source.New(fetch.New(requestTimeout), source.Options{
		Browser: browser.Options{
			ExecPath:   cfg.BrowserPath,
			Visible:    opts.ShowBrowser,
			ProfileDir: browserProfileDir(),
			SpillDir:   cacheDir("tmp"),
		},
	})
	targetFormat := ""
	if opts.ConvertWebP {
		targetFormat = "webp"
	}
	slog.Info("job started",
		"links", len(pages),
		"folderMode", opts.FolderMode,
		"convertWebP", opts.ConvertWebP,
		"packCBZ", opts.PackCBZ,
		"workers", cfg.Workers,
	)
	j := &job.Job{
		Opts: job.Options{
			OutputDir:    opts.OutputDir,
			Workers:      cfg.Workers,
			MinBytes:     int64(opts.MinKB) * 1024,
			MinWidth:     opts.MinWidth,
			MinHeight:    opts.MinHeight,
			Types:        opts.Types,
			FolderMode:   opts.FolderMode,
			TargetFormat: targetFormat,
			PackCBZ:      opts.PackCBZ,
			Versions:     versionTags(opts.Versions),
		},
		Discover:       src.Discover,
		Title:          src.Title,
		Fetch:          src.Fetch,
		Convert:        src.Convert,
		ExistingHashes: dedup.ExistingHashes,
		RecordHashes:   dedup.RecordHashes,
		FolderSource:   dedup.FolderSource,
		RecordSource:   dedup.RecordSource,
		OnEvent: func(ev job.Event) {
			if (ev.Kind == job.Saved || ev.Kind == job.Converted) && ev.Dir != "" {
				a.files.setDir(ev.Dir)
			}
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, jobEvent, ev)
			}
		},
	}

	go func() {
		defer close(done)
		res, err := j.Run(ctx, pages)
		src.Close()
		msg := JobDone{Result: res, Cancelled: errors.Is(err, context.Canceled)}
		if err != nil && !msg.Cancelled {
			msg.Error = err.Error()
		}
		slog.Info("job finished",
			"found", res.Found,
			"saved", len(res.Saved),
			"skipped", len(res.Skipped),
			"failed", len(res.Failed),
			"cancelled", msg.Cancelled,
			"err", msg.Error,
		)
		a.mu.Lock()
		a.cancel = nil
		a.done = nil
		a.mu.Unlock()
		cancel()
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, jobDone, msg)
		}
	}()
	return nil
}

// shutdown cancels any running job and waits briefly for its browser to exit so
// the shared profile lock is released cleanly.
func (a *App) shutdown(_ context.Context) {
	slog.Info("app shutting down")
	a.CancelSeries()
	a.mu.Lock()
	cancel, done := a.cancel, a.done
	a.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	if done != nil {
		select {
		case <-done:
		case <-time.After(shutdownTimeout):
		}
	}
}

// CancelJob stops the running job, if any. Files already saved are kept.
func (a *App) CancelJob() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
	}
}

// normalizeURLs trims the lines, drops empty ones, adds https:// when the
// scheme is missing, and rejects anything that is not a web address.
func normalizeURLs(lines []string) ([]string, error) {
	var pages, bad []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		page, ok := normalizeURL(line)
		if !ok {
			bad = append(bad, page)
			continue
		}
		pages = append(pages, page)
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("not a web address: %s", strings.Join(bad, ", "))
	}
	if len(pages) == 0 {
		return nil, errors.New("add at least one URL")
	}
	return pages, nil
}

// normalizeURL returns the address a job uses for one trimmed line, and
// whether it is a web address.
func normalizeURL(line string) (string, bool) {
	if !strings.Contains(line, "://") {
		line = "https://" + line
	}
	u, err := url.Parse(line)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return line, false
	}
	return u.String(), true
}

// versionTags keys the tags by the addresses normalizeURLs returns, since the
// frontend sends them by the links as queued. Links that are not web
// addresses are left out.
func versionTags(versions map[string]string) map[string]string {
	tags := make(map[string]string, len(versions))
	for link, tag := range versions {
		if page, ok := normalizeURL(strings.TrimSpace(link)); ok && tag != "" {
			tags[page] = tag
		}
	}
	return tags
}

// browserProfileDir keeps the browser's cookies between runs, so a site check
// passed once is remembered. Empty falls back to a temporary profile.
func browserProfileDir() string {
	return cacheDir("browser")
}

func settingsFilePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "manga_downloader", "settings.json")
}

// cacheDir returns a folder for the app's cached data under the user's cache
// folder (%LocalAppData% on Windows), or "" if there is none.
func cacheDir(name string) string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "manga_downloader", name)
}

// closestExistingDir walks up from dir until it finds a folder that exists.
func closestExistingDir(dir string) string {
	for dir != "" {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
	return ""
}
