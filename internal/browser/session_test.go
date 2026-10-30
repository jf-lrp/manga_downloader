package browser

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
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
