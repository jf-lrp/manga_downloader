// Package source reads pages for a job: with plain HTTP when that works, and
// with the browser when the site needs it or the plain HTML shows no images.
package source

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/browser"
	"github.com/jf-lrp/manga_downloader/internal/convert"
	"github.com/jf-lrp/manga_downloader/internal/extract"
	"github.com/jf-lrp/manga_downloader/internal/fetch"
	"github.com/jf-lrp/manga_downloader/internal/sites"
)

// Options configures a Source.
type Options struct {
	Extract extract.Options
	Browser browser.Options
}

// Source implements job discovery and fetching. The browser starts only when
// a page needs it and is shared by the rest of the run.
type Source struct {
	client *fetch.Client
	opts   Options

	mu       sync.Mutex
	browser  *browser.Browser
	captured map[string]browser.Captured
	titles   map[string]string
}

func New(client *fetch.Client, opts Options) *Source {
	return &Source{
		client:   client,
		opts:     opts,
		captured: make(map[string]browser.Captured),
		titles:   make(map[string]string),
	}
}

// Title returns the <title> captured when pageURL was discovered, or "".
func (s *Source) Title(pageURL string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.titles[pageURL]
}

// Close releases any remaining captured images and stops the browser if one was started.
func (s *Source) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, img := range s.captured {
		img.Release()
	}
	clear(s.captured)
	if s.browser != nil {
		s.browser.Close()
		s.browser = nil
	}
}

// Discover returns the image URLs of pageURL in page order.
func (s *Source) Discover(ctx context.Context, pageURL string) ([]string, error) {
	adapter := sites.For(pageURL)
	if adapter.NeedsBrowser() {
		return s.discoverInBrowser(ctx, pageURL, adapter)
	}
	urls, err := s.discoverStatic(ctx, pageURL, adapter)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// Pages that build their images with JavaScript, or that refuse plain
	// requests, often still work in the browser.
	if err != nil || len(urls) == 0 {
		browserURLs, browserErr := s.discoverInBrowser(ctx, pageURL, adapter)
		if browserErr == nil {
			return browserURLs, nil
		}
		if err == nil {
			return nil, browserErr
		}
		return nil, fmt.Errorf("%w (in the browser: %v)", err, browserErr)
	}
	return urls, nil
}

// ListSeries opens a supported series page in the browser and returns its
// available chapters and volumes.
func (s *Source) ListSeries(ctx context.Context, pageURL string) (sites.SeriesInfo, error) {
	adapter := sites.For(pageURL)
	lister, ok := adapter.(sites.SeriesLister)
	if !ok || !lister.IsSeriesURL(pageURL) {
		return sites.SeriesInfo{}, fmt.Errorf("%s does not support series chapter listing for this URL", adapter.Name())
	}
	b, err := s.startBrowser(ctx)
	if err != nil {
		return sites.SeriesInfo{}, err
	}
	page, err := b.Open(ctx, pageURL)
	if err != nil {
		return sites.SeriesInfo{}, err
	}
	defer page.Close()
	return lister.ListSeries(ctx, page)
}

// Convert re-encodes data as ext with Go when it can, and otherwise in the
// browser, which also reads AVIF and writes WebP.
func (s *Source) Convert(ctx context.Context, data []byte, ext string) ([]byte, error) {
	out, err := convert.To(data, ext)
	if !errors.Is(err, convert.ErrUnsupported) {
		return out, err
	}
	b, err := s.startBrowser(ctx)
	if err != nil {
		return nil, err
	}
	return b.Convert(ctx, data, ext)
}

// Fetch returns an image the browser already received, or downloads it. A
// captured image is handed over once and then released, since each page
// image is fetched once per run.
func (s *Source) Fetch(ctx context.Context, imageURL, referer string) (fetch.Image, error) {
	s.mu.Lock()
	img, ok := s.captured[imageURL]
	delete(s.captured, imageURL)
	s.mu.Unlock()
	if ok {
		data, err := img.Bytes()
		img.Release()
		if err == nil {
			return fetch.Image{Data: data, ContentType: img.ContentType, FinalURL: imageURL}, nil
		}
	}
	return s.client.Image(ctx, imageURL, referer)
}

func (s *Source) extractOptions(adapter sites.Adapter) extract.Options {
	opts := s.opts.Extract
	opts.Scope = adapter.Container()
	return opts
}

func (s *Source) discoverStatic(ctx context.Context, pageURL string, adapter sites.Adapter) ([]string, error) {
	body, finalURL, err := s.client.Page(ctx, pageURL)
	if err != nil {
		return nil, err
	}
	if title := extract.Title(bytes.NewReader(body)); title != "" {
		s.mu.Lock()
		s.titles[pageURL] = title
		s.mu.Unlock()
	}
	return extract.Images(bytes.NewReader(body), finalURL, s.extractOptions(adapter))
}

func (s *Source) discoverInBrowser(ctx context.Context, pageURL string, adapter sites.Adapter) ([]string, error) {
	b, err := s.startBrowser(ctx)
	if err != nil {
		return nil, err
	}
	page, err := b.Open(ctx, pageURL)
	if err != nil {
		return nil, err
	}
	defer page.Close()

	collected, err := adapter.LoadAll(ctx, page)
	if err != nil {
		slog.Warn("browser discovery failed", "site", adapter.Name(), "url", pageURL, "err", err)
		return nil, fmt.Errorf("%s: %w", adapter.Name(), err)
	}
	if title, err := browser.Eval[string](page, "document.title"); err == nil {
		if title = strings.TrimSpace(title); title != "" {
			s.mu.Lock()
			s.titles[pageURL] = title
			s.mu.Unlock()
		}
	}
	urls := extract.OrderedUnique(collected)
	if collected == nil {
		if urls, err = s.htmlImages(page, adapter); err != nil {
			return nil, err
		}
	}

	// Images the page did not load itself are downloaded with the browser's
	// cookies, which can include a site check's clearance.
	if cookies, err := page.Cookies(append([]string{finalPageURL(page, pageURL)}, urls...)); err == nil {
		s.client.AddCookies(cookies)
	}
	// Keep only the page images; logos, avatars and the like the page also
	// loaded are not needed.
	images := page.Images()
	s.mu.Lock()
	for _, u := range urls {
		if img, ok := images[u]; ok {
			s.captured[u] = img
		}
	}
	s.mu.Unlock()
	return urls, nil
}

// finalPageURL is the page's address after redirects, or fallback if it
// cannot be read.
func finalPageURL(page *browser.Page, fallback string) string {
	if u, err := page.URL(); err == nil {
		return u
	}
	return fallback
}

// htmlImages reads the image URLs from the page as the browser now shows it.
func (s *Source) htmlImages(page *browser.Page, adapter sites.Adapter) ([]string, error) {
	html, err := page.HTML()
	if err != nil {
		return nil, err
	}
	finalURL, err := page.URL()
	if err != nil {
		return nil, err
	}
	return extract.Images(strings.NewReader(html), finalURL, s.extractOptions(adapter))
}

// startRetryDelay gives an Edge that is still closing, for example from an
// earlier download, time to let go of the profile. A variable for tests.
var startRetryDelay = 2 * time.Second

func (s *Source) startBrowser(ctx context.Context) (*browser.Browser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.browser != nil {
		return s.browser, nil
	}
	b, err := s.launch(ctx)
	if errors.Is(err, browser.ErrNotFound) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("could not start the browser: %w", err)
	}
	s.browser = b
	slog.Info("browser started", "visible", s.opts.Browser.Visible, "customPath", s.opts.Browser.ExecPath != "")
	return b, nil
}

// launch starts the browser on the app's profile. While another Edge process
// still uses that profile, a new one exits at once ("chrome failed to start"),
// so launch tries again after a pause and then falls back to a temporary
// profile: the download still works, only without the saved site cookies.
func (s *Source) launch(ctx context.Context) (*browser.Browser, error) {
	opts := s.opts.Browser
	b, err := browser.Start(ctx, opts)
	if err == nil || errors.Is(err, browser.ErrNotFound) {
		return b, err
	}
	slog.Warn("browser profile busy, retrying", "execPath", opts.ExecPath, "err", err)
	select {
	case <-time.After(startRetryDelay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if b, err = browser.Start(ctx, opts); err == nil || opts.ProfileDir == "" {
		return b, err
	}
	slog.Warn("falling back to temporary browser profile", "execPath", opts.ExecPath, "err", err)
	opts.ProfileDir = ""
	b, tempErr := browser.Start(ctx, opts)
	if tempErr == nil {
		return b, nil
	}
	slog.Warn("temporary browser profile also failed", "execPath", opts.ExecPath, "err", tempErr)
	return nil, err
}
