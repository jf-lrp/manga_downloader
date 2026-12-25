package browser

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

const (
	// bodyWait bounds how long Images waits for image bodies still being read.
	bodyWait = 10 * time.Second

	windowWidth  = 1280
	windowHeight = 900
)

// maxCaptureBytes skips image bodies larger than plain downloads accept; such
// images fall back to the HTTP client, which enforces the same cap. A
// variable so tests can lower it.
var maxCaptureBytes = 100 << 20

// maxMemoryCaptureBytes bounds how many captured image bytes a Page keeps in
// RAM before spilling additional captures to temporary files. A variable so
// tests can lower it.
var maxMemoryCaptureBytes int64 = 32 << 20

// Options configures a browser session.
type Options struct {
	// ExecPath is the browser to run. Empty means Locate.
	ExecPath string
	// Visible shows the browser window instead of running headless, for
	// example to get past a site's check by hand.
	Visible bool
	// ProfileDir keeps the browser profile, and with it site cookies,
	// between runs. Empty uses a temporary profile.
	ProfileDir string
	// SpillDir is an optional root directory for spilling large page captures
	// to temp files.
	SpillDir string
}

// Browser is a running browser. Pages open as tabs in it.
type Browser struct {
	ctx     context.Context
	cancel  context.CancelFunc
	visible bool

	convSem  chan struct{}
	convMu   sync.Mutex
	convTabs []*convertTab

	spillRoot   string
	spillMu     sync.Mutex
	runSpillDir string
}

// Start launches the browser. It stops when ctx ends or Close is called.
func Start(ctx context.Context, opts Options) (*Browser, error) {
	path := opts.ExecPath
	if path == "" {
		var err error
		if path, err = Locate(); err != nil {
			return nil, err
		}
	}
	allocOpts := slices.Clone(chromedp.DefaultExecAllocatorOptions[:])
	// A fixed desktop size gives sites the same layout every run.
	allocOpts = append(allocOpts, chromedp.ExecPath(path), chromedp.WindowSize(windowWidth, windowHeight))
	if runtime.GOOS == "windows" {
		allocOpts = append(allocOpts,
			chromedp.NoInheritEnv,
			chromedp.Env(cleanBrowserEnv(os.Environ())...),
			chromedp.Flag("edge-skip-compat-layer-relaunch", true),
			chromedp.Flag("do-not-de-elevate", true),
		)
	}
	if opts.ProfileDir != "" {
		allocOpts = append(allocOpts, chromedp.UserDataDir(opts.ProfileDir))
	}
	if opts.Visible {
		allocOpts = append(allocOpts, chromedp.VisibleWindow)
	}
	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, allocOpts...)
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	b := &Browser{
		ctx:       browserCtx,
		cancel:    func() { browserCancel(); allocCancel() },
		visible:   opts.Visible,
		convSem:   make(chan struct{}, min(4, max(1, runtime.NumCPU()))),
		spillRoot: opts.SpillDir,
	}

	// Start it now so a missing or broken browser fails here, not mid-job.
	if err := chromedp.Do(browserCtx, chromedp.Navigate("about:blank")); err != nil {
		b.Close()
		return nil, fmt.Errorf("start browser: %w", err)
	}
	return b, nil
}

// cleanBrowserEnv returns env without Windows compatibility shim variables
// (__COMPAT_LAYER) that cause Edge/Chrome to self-relaunch and drop chromedp's
// debugging pipe handles.
func cleanBrowserEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "__COMPAT_LAYER") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// ensureSpillDir lazily creates and returns the per-run directory for spilled
// page captures.
func (b *Browser) ensureSpillDir() (string, error) {
	b.spillMu.Lock()
	defer b.spillMu.Unlock()
	if b.runSpillDir != "" {
		return b.runSpillDir, nil
	}
	root := b.spillRoot
	if root != "" {
		if err := os.MkdirAll(root, 0o755); err != nil {
			root = os.TempDir()
		}
	}
	dir, err := os.MkdirTemp(root, "run-*")
	if err != nil {
		return "", err
	}
	b.runSpillDir = dir
	return dir, nil
}

// spillBody writes data to a temporary file in the run spill directory.
func (b *Browser) spillBody(data []byte) (string, error) {
	dir, err := b.ensureSpillDir()
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "img-*.bin")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

// Close stops the browser and removes a temporary profile.
func (b *Browser) Close() {
	b.convMu.Lock()
	tabs := b.convTabs
	b.convTabs = nil
	b.convMu.Unlock()
	for _, tab := range tabs {
		tab.cancel()
	}
	b.cancel()
	b.spillMu.Lock()
	if b.runSpillDir != "" {
		_ = os.RemoveAll(b.runSpillDir)
		b.runSpillDir = ""
	}
	b.spillMu.Unlock()
}

// Captured is an image body the browser received, stored either in Data or
// spilled to a temporary file at Path.
type Captured struct {
	Data        []byte
	Path        string
	ContentType string
}

// Bytes returns the captured image bytes, reading from Path if spilled to disk.
func (c Captured) Bytes() ([]byte, error) {
	if c.Path != "" {
		return os.ReadFile(c.Path)
	}
	return c.Data, nil
}

// Release removes the spilled temporary file, if any.
func (c Captured) Release() {
	if c.Path != "" {
		_ = os.Remove(c.Path)
	}
}

// Page is a browser tab showing one page. It records the image responses the
// page receives so they can be saved without downloading them again.
type Page struct {
	browser *Browser
	ctx     context.Context
	cancel  context.CancelFunc

	mu sync.Mutex
	// requested holds each request's first URL, before any redirect.
	requested map[network.RequestID]string
	// loading holds image responses whose body has not finished yet.
	loading map[network.RequestID]network.Response
	// finished holds the size of requests that finished before their
	// response event was handled, since the event streams are read separately.
	finished map[network.RequestID]float64
	// nonImage tracks non-image responses whose LoadingFinished has not arrived yet.
	nonImage map[network.RequestID]struct{}
	images   map[string]Captured
	memBytes int64
	reading  int
}

// Open opens pageURL in a new tab and waits for it to load. The tab closes
// when ctx ends or Close is called.
func (b *Browser) Open(ctx context.Context, pageURL string) (*Page, error) {
	tabCtx, tabCancel := chromedp.NewContext(b.ctx)
	stop := context.AfterFunc(ctx, tabCancel)
	p := &Page{
		browser:   b,
		ctx:       tabCtx,
		cancel:    func() { stop(); tabCancel() },
		requested: make(map[network.RequestID]string),
		loading:   make(map[network.RequestID]network.Response),
		finished:  make(map[network.RequestID]float64),
		nonImage:  make(map[network.RequestID]struct{}),
		images:    make(map[string]Captured),
	}

	// Subscribe before navigating so no response is missed.
	requests := chromedp.Events(tabCtx, network.RequestWillBeSent)
	responses := chromedp.Events(tabCtx, network.ResponseReceived)
	finished := chromedp.Events(tabCtx, network.LoadingFinished)
	failed := chromedp.Events(tabCtx, network.LoadingFailed)
	go func() {
		for ev, err := range requests {
			if err != nil {
				return
			}
			p.onRequest(ev.RequestID, ev.Request.URL)
		}
	}()
	go func() {
		for ev, err := range responses {
			if err != nil {
				return
			}
			if ev.Response != nil {
				p.onResponse(ev.RequestID, ev.Type, *ev.Response)
			}
		}
	}()
	go func() {
		for ev, err := range finished {
			if err != nil {
				return
			}
			p.onFinished(ev.RequestID, ev.EncodedDataLength)
		}
	}()
	go func() {
		for ev, err := range failed {
			if err != nil {
				return
			}
			p.onFailed(ev.RequestID)
		}
	}()

	if err := chromedp.Do(tabCtx, chromedp.Navigate(pageURL)); err != nil {
		p.Close()
		return nil, fmt.Errorf("open %s: %w", pageURL, err)
	}
	return p, nil
}

// Close closes the tab.
func (p *Page) Close() {
	p.cancel()
}

// Visible reports whether the user can see the page's window, and so act in it
// by hand.
func (p *Page) Visible() bool {
	return p.browser != nil && p.browser.visible
}

// Eval runs JavaScript in the page, waits for a returned promise, and decodes
// the result into T.
func Eval[T any](p *Page, js string) (T, error) {
	return chromedp.Run(p.ctx, chromedp.Evaluate[T](js, chromedp.EvalAwaitPromise))
}

// HTML returns the page's current DOM as HTML.
func (p *Page) HTML() (string, error) {
	return Eval[string](p, "document.documentElement.outerHTML")
}

// URL returns the page's current address, after any redirects.
func (p *Page) URL() (string, error) {
	return Eval[string](p, "location.href")
}

// Images returns the image bodies received so far, keyed by both the
// requested and the final URL. It first waits briefly for bodies still
// being read.
func (p *Page) Images() map[string]Captured {
	deadline := time.Now().Add(bodyWait)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
waitLoop:
	for {
		p.mu.Lock()
		reading := p.reading
		p.mu.Unlock()
		if reading == 0 || time.Now().After(deadline) {
			break
		}
		select {
		case <-p.ctx.Done():
			break waitLoop
		case <-ticker.C:
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return maps.Clone(p.images)
}

// Cookies returns the cookies the browser would send to urls, such as a page
// and its images, for requests made outside the browser. Domain keeps the
// browser's form: a leading dot for a domain cookie, none for a cookie that
// belongs to one host only.
func (p *Page) Cookies(urls []string) ([]*http.Cookie, error) {
	if len(urls) == 0 {
		return nil, nil
	}
	res, err := chromedp.Call(p.ctx, network.GetCookies, network.GetCookiesParams{URLs: urls})
	if err != nil {
		return nil, err
	}
	cookies := make([]*http.Cookie, 0, len(res.Cookies))
	for _, c := range res.Cookies {
		cookies = append(cookies, &http.Cookie{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			Secure:   c.Secure,
			HttpOnly: c.HTTPOnly,
		})
	}
	return cookies, nil
}

func (p *Page) onRequest(id network.RequestID, url string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, nonImg := p.nonImage[id]; nonImg {
		return
	}
	// Redirects reuse the request ID; keep the URL the page asked for.
	if _, ok := p.requested[id]; !ok {
		p.requested[id] = url
	}
}

func (p *Page) onResponse(id network.RequestID, typ network.ResourceType, resp network.Response) {
	p.mu.Lock()
	defer p.mu.Unlock()
	isImage := strings.HasPrefix(resp.MimeType, "image/") || typ == network.ResourceTypeImage
	if !isImage {
		if _, ok := p.finished[id]; ok {
			delete(p.finished, id)
		} else {
			p.nonImage[id] = struct{}{}
		}
		delete(p.loading, id)
		delete(p.requested, id)
		return
	}
	if size, ok := p.finished[id]; ok {
		delete(p.finished, id)
		p.readBody(id, resp, size)
		return
	}
	p.loading[id] = resp
}

func (p *Page) onFinished(id network.RequestID, size float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.nonImage[id]; ok {
		delete(p.nonImage, id)
		delete(p.requested, id)
		return
	}
	resp, ok := p.loading[id]
	if !ok {
		p.finished[id] = size
		return
	}
	delete(p.loading, id)
	p.readBody(id, resp, size)
}

func (p *Page) onFailed(id network.RequestID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.loading, id)
	delete(p.finished, id)
	delete(p.requested, id)
	delete(p.nonImage, id)
}

// readBody fetches a finished image's body in the background, unless it is
// over maxCaptureBytes. The caller holds p.mu.
func (p *Page) readBody(id network.RequestID, resp network.Response, size float64) {
	if size > float64(maxCaptureBytes) {
		delete(p.requested, id)
		return
	}
	p.reading++
	go func() {
		res, err := chromedp.Call(p.ctx, network.GetResponseBody, network.GetResponseBodyParams{RequestID: id})
		p.mu.Lock()
		requested := p.requested[id]
		delete(p.requested, id)
		// The transferred size can be compressed; check the real size too.
		if err != nil || len(res.Body) > maxCaptureBytes {
			p.reading--
			p.mu.Unlock()
			return
		}
		contentType := resp.MimeType
		if !strings.HasPrefix(contentType, "image/") {
			sniffed := http.DetectContentType(res.Body)
			if !strings.HasPrefix(sniffed, "image/") {
				p.reading--
				p.mu.Unlock()
				return
			}
			contentType = sniffed
		}
		shouldSpill := p.browser != nil && p.memBytes+int64(len(res.Body)) > maxMemoryCaptureBytes
		if !shouldSpill {
			p.memBytes += int64(len(res.Body))
			img := Captured{Data: res.Body, ContentType: contentType}
			p.images[resp.URL] = img
			if requested != "" {
				p.images[requested] = img
			}
			p.reading--
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()

		tmpPath, spillErr := p.browser.spillBody(res.Body)

		p.mu.Lock()
		var img Captured
		if spillErr == nil {
			img = Captured{Path: tmpPath, ContentType: contentType}
		} else {
			img = Captured{Data: res.Body, ContentType: contentType}
		}
		p.images[resp.URL] = img
		if requested != "" {
			p.images[requested] = img
		}
		p.reading--
		p.mu.Unlock()
	}()
}
