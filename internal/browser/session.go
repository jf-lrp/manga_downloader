package browser

import (
	"context"
	"fmt"
	"maps"
	"net/http"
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
}

// Browser is a running browser. Pages open as tabs in it.
type Browser struct {
	ctx    context.Context
	cancel context.CancelFunc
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
	if opts.ProfileDir != "" {
		allocOpts = append(allocOpts, chromedp.UserDataDir(opts.ProfileDir))
	}
	if opts.Visible {
		allocOpts = append(allocOpts, chromedp.VisibleWindow)
	}
	allocCtx, allocCancel := chromedp.NewExecAllocator(ctx, allocOpts...)
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	b := &Browser{ctx: browserCtx, cancel: func() { browserCancel(); allocCancel() }}

	// Start it now so a missing or broken browser fails here, not mid-job.
	if err := chromedp.Do(browserCtx, chromedp.Navigate("about:blank")); err != nil {
		b.Close()
		return nil, fmt.Errorf("start browser: %w", err)
	}
	return b, nil
}

// Close stops the browser and removes a temporary profile.
func (b *Browser) Close() {
	b.cancel()
}

// Captured is an image body the browser received.
type Captured struct {
	Data        []byte
	ContentType string
}

// Page is a browser tab showing one page. It records the image responses the
// page receives so they can be saved without downloading them again.
type Page struct {
	ctx    context.Context
	cancel context.CancelFunc

	mu sync.Mutex
	// requested holds each request's first URL, before any redirect.
	requested map[network.RequestID]string
	// loading holds image responses whose body has not finished yet.
	loading map[network.RequestID]network.Response
	// finished holds the size of requests that finished before their
	// response event was handled, since the event streams are read separately.
	finished map[network.RequestID]float64
	images   map[string]Captured
	reading  int
}

// Open opens pageURL in a new tab and waits for it to load. The tab closes
// when ctx ends or Close is called.
func (b *Browser) Open(ctx context.Context, pageURL string) (*Page, error) {
	tabCtx, tabCancel := chromedp.NewContext(b.ctx)
	stop := context.AfterFunc(ctx, tabCancel)
	p := &Page{
		ctx:       tabCtx,
		cancel:    func() { stop(); tabCancel() },
		requested: make(map[network.RequestID]string),
		loading:   make(map[network.RequestID]network.Response),
		finished:  make(map[network.RequestID]float64),
		images:    make(map[string]Captured),
	}

	// Subscribe before navigating so no response is missed.
	requests := chromedp.Events(tabCtx, network.RequestWillBeSent)
	responses := chromedp.Events(tabCtx, network.ResponseReceived)
	finished := chromedp.Events(tabCtx, network.LoadingFinished)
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
			if ev.Response != nil && strings.HasPrefix(ev.Response.MimeType, "image/") {
				p.onImageResponse(ev.RequestID, *ev.Response)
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
	for {
		p.mu.Lock()
		reading := p.reading
		p.mu.Unlock()
		if reading == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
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
	// Redirects reuse the request ID; keep the URL the page asked for.
	if _, ok := p.requested[id]; !ok {
		p.requested[id] = url
	}
}

func (p *Page) onImageResponse(id network.RequestID, resp network.Response) {
	p.mu.Lock()
	defer p.mu.Unlock()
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
	resp, ok := p.loading[id]
	if !ok {
		p.finished[id] = size
		return
	}
	delete(p.loading, id)
	p.readBody(id, resp, size)
}

// readBody fetches a finished image's body in the background, unless it is
// over maxCaptureBytes. The caller holds p.mu.
func (p *Page) readBody(id network.RequestID, resp network.Response, size float64) {
	if size > float64(maxCaptureBytes) {
		return
	}
	p.reading++
	requested := p.requested[id]
	go func() {
		res, err := chromedp.Call(p.ctx, network.GetResponseBody, network.GetResponseBodyParams{RequestID: id})
		p.mu.Lock()
		defer p.mu.Unlock()
		p.reading--
		// The transferred size can be compressed; check the real size too.
		if err != nil || len(res.Body) > maxCaptureBytes {
			return
		}
		img := Captured{Data: res.Body, ContentType: resp.MimeType}
		p.images[resp.URL] = img
		if requested != "" {
			p.images[requested] = img
		}
	}()
}
