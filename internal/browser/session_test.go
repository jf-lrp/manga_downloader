package browser

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// startBrowser starts a headless browser, or skips the test if none is
// installed.
func startBrowser(t *testing.T) *Browser {
	t.Helper()
	if _, err := Locate(); errors.Is(err, ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	b, err := Start(ctx, Options{})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(b.Close)
	return b
}

func TestPageCapturesScriptedImages(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewGray(image.Rect(0, 0, 30, 40)))
	pngData := buf.Bytes()

	mux := http.NewServeMux()
	// The page adds its images from JavaScript, so a plain HTML fetch would
	// find none.
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc"})
		w.Write([]byte(`<body><div id="reader"></div><script>
			setTimeout(() => {
				for (const src of ['/img/1.png', '/moved']) {
					const img = document.createElement('img')
					img.src = src
					document.getElementById('reader').append(img)
				}
			}, 100)
		</script></body>`))
	})
	mux.HandleFunc("/img/1.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/img/2.png", http.StatusFound)
	})
	mux.HandleFunc("/img/2.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	b := startBrowser(t)
	p, err := b.Open(context.Background(), srv.URL+"/page")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer p.Close()

	loaded, err := Eval[bool](p, `new Promise(resolve => {
		const check = () => {
			const imgs = document.querySelectorAll('#reader img')
			if (imgs.length === 2 && [...imgs].every(i => i.complete)) resolve(true)
			else setTimeout(check, 50)
		}
		check()
	})`)
	if err != nil || !loaded {
		t.Fatalf("waiting for images: %v", err)
	}

	html, err := p.HTML()
	if err != nil || !strings.Contains(html, `src="/img/1.png"`) {
		t.Errorf("HTML missing the scripted image: %v", err)
	}

	images := p.Images()
	for _, u := range []string{srv.URL + "/img/1.png", srv.URL + "/moved", srv.URL + "/img/2.png"} {
		got, ok := images[u]
		if !ok || !bytes.Equal(got.Data, pngData) || got.ContentType != "image/png" {
			t.Errorf("image %s: captured=%v type=%q", u, ok, got.ContentType)
		}
	}

	cookies, err := p.Cookies([]string{srv.URL + "/page"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range cookies {
		found = found || (c.Name == "session" && c.Value == "abc")
	}
	if !found {
		t.Errorf("cookies %v missing session=abc", cookies)
	}
}

func TestPageVisible(t *testing.T) {
	for _, visible := range []bool{true, false} {
		if got := (&Page{browser: &Browser{visible: visible}}).Visible(); got != visible {
			t.Errorf("Visible() = %v, want %v", got, visible)
		}
	}
}

func TestOpenReportsBadAddress(t *testing.T) {
	b := startBrowser(t)
	if _, err := b.Open(context.Background(), "http://127.0.0.1:1/unreachable"); err == nil {
		t.Error("expected an error for an unreachable page")
	}
}

func TestConvert(t *testing.T) {
	b := startBrowser(t)
	var buf bytes.Buffer
	png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 30, 40)))

	tests := []struct{ ext, magic string }{
		{"webp", "WEBP"},
		{"jpg", "\xff\xd8\xff"},
		{"png", "\x89PNG"},
	}
	for _, tt := range tests {
		out, err := b.Convert(context.Background(), buf.Bytes(), tt.ext)
		if err != nil {
			t.Fatalf("Convert to %s: %v", tt.ext, err)
		}
		if !strings.Contains(string(out[:min(len(out), 16)]), tt.magic) {
			t.Errorf("Convert to %s gave % x", tt.ext, out[:min(len(out), 16)])
		}
	}
	if _, err := b.Convert(context.Background(), buf.Bytes(), "gif"); err == nil {
		t.Error("expected an error for a type the canvas cannot write")
	}
	if _, err := b.Convert(context.Background(), []byte("not an image"), "png"); err == nil {
		t.Error("expected an error for data the browser cannot decode")
	}
}

func TestPageSkipsOversizedBodies(t *testing.T) {
	defer func(old int) { maxCaptureBytes = old }(maxCaptureBytes)
	maxCaptureBytes = 2000

	small := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`)
	big := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><!--` + strings.Repeat("x", 5000) + `--></svg>`)
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<img src="/small.svg"><img src="/big.svg">`))
	})
	for path, body := range map[string][]byte{"/small.svg": small, "/big.svg": big} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write(body)
		})
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()

	b := startBrowser(t)
	p, err := b.Open(context.Background(), srv.URL+"/page")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err := Eval[bool](p, `new Promise((resolve) => {
		const check = () => [...document.images].every((i) => i.complete) ? resolve(true) : setTimeout(check, 50)
		check()
	})`); err != nil {
		t.Fatal(err)
	}
	images := p.Images()
	if _, ok := images[srv.URL+"/small.svg"]; !ok {
		t.Error("small image not captured")
	}
	if _, ok := images[srv.URL+"/big.svg"]; ok {
		t.Error("image over the cap was captured")
	}
}

// TestCookiesOnlyForGivenURLs sets a cookie on two hosts and checks that
// asking for one host's URLs leaves out the other's.
func TestCookiesOnlyForGivenURLs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "from", Value: strings.Split(r.Host, ":")[0], Path: "/"})
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<body>ok</body>"))
	}))
	defer srv.Close()
	ip := srv.URL
	named := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)

	b := startBrowser(t)
	for _, u := range []string{ip, named} {
		p, err := b.Open(context.Background(), u+"/page")
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
	}
	p, err := b.Open(context.Background(), ip+"/page")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	cookies, err := p.Cookies([]string{ip + "/img/1.png"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cookies) != 1 || cookies[0].Value != "127.0.0.1" || strings.HasPrefix(cookies[0].Domain, ".") {
		t.Errorf("cookies = %+v, want only the host-only cookie of 127.0.0.1", cookies)
	}
}

func TestPageCapturesOctetStreamAndCleansUpMaps(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewGray(image.Rect(0, 0, 12, 16)))
	pngData := buf.Bytes()

	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<head><link rel="icon" href="data:,"></head><script src="/app.js"></script><img src="/img/octet"><img src="/img/bad">`))
	})
	mux.HandleFunc("/app.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		w.Write([]byte(`/* empty */`))
	})
	mux.HandleFunc("/img/octet", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(pngData)
	})
	mux.HandleFunc("/img/bad", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write([]byte("not an image at all"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	b := startBrowser(t)
	p, err := b.Open(context.Background(), srv.URL+"/page")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	if _, err := Eval[bool](p, `new Promise((resolve) => {
		const check = () => [...document.images].every((i) => i.complete) ? resolve(true) : setTimeout(check, 50)
		check()
	})`); err != nil {
		t.Fatal(err)
	}

	images := p.Images()
	got, ok := images[srv.URL+"/img/octet"]
	if !ok || !bytes.Equal(got.Data, pngData) || got.ContentType != "image/png" {
		t.Errorf("octet-stream image: ok=%v type=%q", ok, got.ContentType)
	}
	if _, ok := images[srv.URL+"/img/bad"]; ok {
		t.Error("non-image octet-stream body should not be captured")
	}

	p.mu.Lock()
	leftoverRequested := len(p.requested)
	leftoverFinished := len(p.finished)
	leftoverNonImage := len(p.nonImage)
	p.mu.Unlock()
	if leftoverRequested != 0 || leftoverFinished != 0 || leftoverNonImage != 0 {
		t.Errorf("leftover map entries: requested=%d finished=%d nonImage=%d", leftoverRequested, leftoverFinished, leftoverNonImage)
	}
}

func TestImagesStopsWaitOnTabCancel(t *testing.T) {
	b := startBrowser(t)
	ctx, cancel := context.WithCancel(context.Background())
	p, err := b.Open(ctx, "about:blank")
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.reading = 1
	p.mu.Unlock()

	start := time.Now()
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	p.Images()
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("Images() blocked for %v after cancel", elapsed)
	}
}

func TestConvertPoolConcurrent(t *testing.T) {
	b := startBrowser(t)
	var buf bytes.Buffer
	png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 20, 20)))
	src := buf.Bytes()

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := b.Convert(context.Background(), src, "webp")
			if err != nil {
				errs <- err
				return
			}
			if !strings.Contains(string(out[:min(len(out), 16)]), "WEBP") {
				errs <- errors.New("not webp")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	b.convMu.Lock()
	pooled := len(b.convTabs)
	b.convMu.Unlock()
	if pooled == 0 || pooled > cap(b.convSem) {
		t.Errorf("pooled tabs = %d, want 1..%d", pooled, cap(b.convSem))
	}
}

func TestPageSpillsOverMemoryBudget(t *testing.T) {
	if _, err := Locate(); errors.Is(err, ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	defer func(old int64) { maxMemoryCaptureBytes = old }(maxMemoryCaptureBytes)
	maxMemoryCaptureBytes = 50

	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 40, 40))); err != nil {
		t.Fatal(err)
	}
	pngData := buf.Bytes()
	if int64(len(pngData)) <= maxMemoryCaptureBytes {
		t.Fatalf("test PNG size = %d, want > %d", len(pngData), maxMemoryCaptureBytes)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<img src="/img/1.png"><img src="/img/2.png"><img src="/img/3.png">`))
	})
	for _, path := range []string{"/img/1.png", "/img/2.png", "/img/3.png"} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			w.Write(pngData)
		})
	}
	srv := httptest.NewServer(mux)
	defer srv.Close()

	spillRoot := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	b, err := Start(ctx, Options{SpillDir: spillRoot})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer b.Close()

	p, err := b.Open(ctx, srv.URL+"/page")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer p.Close()

	if _, err := Eval[bool](p, `new Promise((resolve) => {
		const check = () => [...document.images].every((i) => i.complete) ? resolve(true) : setTimeout(check, 50)
		check()
	})`); err != nil {
		t.Fatal(err)
	}

	images := p.Images()
	spilled := 0
	for _, path := range []string{"/img/1.png", "/img/2.png", "/img/3.png"} {
		u := srv.URL + path
		got, ok := images[u]
		if !ok {
			t.Fatalf("missing captured image %s", u)
		}
		if got.ContentType != "image/png" {
			t.Errorf("%s: ContentType = %q, want image/png", u, got.ContentType)
		}
		data, err := got.Bytes()
		if err != nil {
			t.Fatalf("%s: Bytes(): %v", u, err)
		}
		if !bytes.Equal(data, pngData) {
			t.Errorf("%s: Bytes() mismatch (len=%d, want=%d)", u, len(data), len(pngData))
		}
		if got.Path != "" {
			spilled++
			if got.Data != nil {
				t.Errorf("%s: spilled entry kept non-nil Data", u)
			}
			if !strings.HasPrefix(got.Path, spillRoot) {
				t.Errorf("%s: spilled path %q not under %q", u, got.Path, spillRoot)
			}
			got.Release()
			if _, err := os.Stat(got.Path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: spilled file %q still exists after Release: %v", u, got.Path, err)
			}
		}
	}
	if spilled == 0 {
		t.Fatal("expected at least one captured image to spill to disk")
	}

	runDirs, err := filepath.Glob(filepath.Join(spillRoot, "run-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(runDirs) != 1 {
		t.Fatalf("run-* dirs before Close = %v, want 1", runDirs)
	}

	p.Close()
	b.Close()

	runDirs, err = filepath.Glob(filepath.Join(spillRoot, "run-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(runDirs) != 0 {
		t.Errorf("run-* dirs after Close = %v, want 0", runDirs)
	}
}

func TestCleanBrowserEnv(t *testing.T) {
	in := []string{
		"PATH=C:\\Windows",
		"__COMPAT_LAYER=HIGHDPIAWARE",
		"LOCALAPPDATA=C:\\Users\\test\\AppData\\Local",
		"__compat_layer=WIN8RTM",
		"MALFORMED_NO_EQUALS",
	}
	want := []string{
		"PATH=C:\\Windows",
		"LOCALAPPDATA=C:\\Users\\test\\AppData\\Local",
		"MALFORMED_NO_EQUALS",
	}
	got := cleanBrowserEnv(in)
	if !slices.Equal(got, want) {
		t.Fatalf("cleanBrowserEnv() = %v, want %v", got, want)
	}
}

func TestStartIgnoresCompatLayer(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-specific compatibility layer test")
	}
	if _, err := Locate(); errors.Is(err, ErrNotFound) {
		t.Skip("no browser installed on this machine")
	}
	t.Setenv("__COMPAT_LAYER", "HIGHDPIAWARE")

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	b, err := Start(ctx, Options{})
	if err != nil {
		t.Fatalf("Start with __COMPAT_LAYER set: %v", err)
	}
	t.Cleanup(b.Close)
}
