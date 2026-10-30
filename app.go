package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/jf-lrp/manga_downloader/internal/browser"
	"github.com/jf-lrp/manga_downloader/internal/extract"
	"github.com/jf-lrp/manga_downloader/internal/fetch"
	"github.com/jf-lrp/manga_downloader/internal/job"
	"github.com/jf-lrp/manga_downloader/internal/source"
	"github.com/jf-lrp/manga_downloader/internal/thumbs"
)

// Events sent to the frontend while a job runs.
const (
	jobEvent = "job:event"
	jobDone  = "job:done"
)

const requestTimeout = 30 * time.Second

// JobOptions are the settings the frontend sends with StartJob.
type JobOptions struct {
	OutputDir      string   `json:"outputDir"`
	MinKB          int      `json:"minKB"`
	MinWidth       int      `json:"minWidth"`
	MinHeight      int      `json:"minHeight"`
	Types          []string `json:"types"`
	CSSBackgrounds bool     `json:"cssBackgrounds"`
	// ShowBrowser shows the browser window for pages that need it, so a
	// site's check can be passed by hand.
	ShowBrowser bool `json:"showBrowser"`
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
	// files serves the viewer's folder under /files/.
	files *folderServer
}

func NewApp() *App {
	files := &folderServer{}
	if dir := cacheDir("thumbs"); dir != "" {
		files.thumbs = thumbs.New(dir)
	}
	return &App{files: files}
}

// startup keeps the Wails context so later methods can call runtime functions.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if a.files.thumbs != nil {
		go a.files.thumbs.Prune()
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

// PickFolder opens the native folder dialog at the closest existing folder to
// current. It returns "" if the user cancels.
func (a *App) PickFolder(current string) (string, error) {
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title:                "Choose where to save images",
		DefaultDirectory:     closestExistingDir(current),
		CanCreateDirectories: true,
	})
}

// StartJob starts downloading urls in the background. Progress arrives as
// job:event events and the summary as a job:done event.
func (a *App) StartJob(urls []string, opts JobOptions) error {
	pages, err := normalizeURLs(urls)
	if err != nil {
		return err
	}
	if strings.TrimSpace(opts.OutputDir) == "" {
		return errors.New("choose a folder to save to")
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		return errors.New("a download is already running")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.cancel = cancel

	src := source.New(fetch.New(requestTimeout), source.Options{
		Extract: extract.Options{CSSBackgrounds: opts.CSSBackgrounds},
		Browser: browser.Options{Visible: opts.ShowBrowser, ProfileDir: browserProfileDir()},
	})
	j := &job.Job{
		Opts: job.Options{
			OutputDir: opts.OutputDir,
			MinBytes:  int64(opts.MinKB) * 1024,
			MinWidth:  opts.MinWidth,
			MinHeight: opts.MinHeight,
			Types:     opts.Types,
		},
		Discover: src.Discover,
		Fetch:    src.Fetch,
		Convert:  src.Convert,
		OnEvent:  func(ev job.Event) { runtime.EventsEmit(a.ctx, jobEvent, ev) },
	}

	go func() {
		res, err := j.Run(ctx, pages)
		src.Close()
		done := JobDone{Result: res, Cancelled: errors.Is(err, context.Canceled)}
		if err != nil && !done.Cancelled {
			done.Error = err.Error()
		}
		a.mu.Lock()
		a.cancel = nil
		a.mu.Unlock()
		cancel()
		runtime.EventsEmit(a.ctx, jobDone, done)
	}()
	return nil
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
		if !strings.Contains(line, "://") {
			line = "https://" + line
		}
		u, err := url.Parse(line)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			bad = append(bad, line)
			continue
		}
		pages = append(pages, u.String())
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("not a web address: %s", strings.Join(bad, ", "))
	}
	if len(pages) == 0 {
		return nil, errors.New("add at least one URL")
	}
	return pages, nil
}

// browserProfileDir keeps the browser's cookies between runs, so a site check
// passed once is remembered. Empty falls back to a temporary profile.
func browserProfileDir() string {
	return cacheDir("browser")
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
