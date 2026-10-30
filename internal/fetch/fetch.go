// Package fetch downloads pages and images over HTTP with browser-like
// headers, timeouts and a shared cookie jar.
package fetch

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// UserAgent matches a current Edge on Windows, since some image hosts refuse
// requests that do not look like a browser.
const UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36 Edg/130.0.0.0"

const (
	maxPageBytes  = 20 << 20
	maxImageBytes = 100 << 20

	// idlePerHost keeps a connection open for each parallel download to the
	// same host; Go's default of 2 made the others reconnect every time.
	idlePerHost = 8
)

// StatusError reports a response with a non-2xx status code.
type StatusError struct {
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("HTTP %d %s", e.Code, http.StatusText(e.Code))
}

// Image is a downloaded image body with its response metadata.
type Image struct {
	Data        []byte
	ContentType string
	// FinalURL is the URL after redirects.
	FinalURL string
}

// Client fetches pages and images. It is safe for concurrent use.
type Client struct {
	http *http.Client
}

// New returns a Client whose requests time out after timeout. Redirects are
// followed and cookies are kept between requests.
func New(timeout time.Duration) *Client {
	jar, _ := cookiejar.New(nil)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = idlePerHost
	return &Client{http: &http.Client{Timeout: timeout, Jar: jar, Transport: transport}}
}

// AddCookies adds cookies read from a browser, so later requests to their
// hosts send them. Domain is in the browser's form: ".example.com" for a
// cookie shared with subdomains, "example.com" for one that only belongs to
// that host. Cookies without a Domain are ignored.
func (c *Client) AddCookies(cookies []*http.Cookie) {
	for _, cookie := range cookies {
		host := strings.TrimPrefix(cookie.Domain, ".")
		if host == "" {
			continue
		}
		u := &url.URL{Scheme: "https", Host: host, Path: "/"}
		if !strings.HasPrefix(cookie.Domain, ".") {
			// A Domain attribute would make the jar share it with subdomains.
			hostOnly := *cookie
			hostOnly.Domain = ""
			cookie = &hostOnly
		}
		c.http.Jar.SetCookies(u, []*http.Cookie{cookie})
	}
}

// Page returns the HTML of pageURL and the URL it ended up at after redirects.
func (c *Client) Page(ctx context.Context, pageURL string) ([]byte, string, error) {
	resp, err := c.get(ctx, pageURL, "", "text/html,application/xhtml+xml,*/*;q=0.8")
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, err := readLimited(resp.Body, maxPageBytes)
	if err != nil {
		return nil, "", err
	}
	return body, resp.Request.URL.String(), nil
}

// Image downloads imageURL, sending referer as the Referer header when set.
// It does not check the Content-Type; callers decide what counts as an image.
func (c *Client) Image(ctx context.Context, imageURL, referer string) (Image, error) {
	resp, err := c.get(ctx, imageURL, referer, "image/avif,image/webp,image/*,*/*;q=0.8")
	if err != nil {
		return Image{}, err
	}
	defer resp.Body.Close()
	data, err := readLimited(resp.Body, maxImageBytes)
	if err != nil {
		return Image{}, err
	}
	return Image{
		Data:        data,
		ContentType: resp.Header.Get("Content-Type"),
		FinalURL:    resp.Request.URL.String(),
	}, nil
}

func (c *Client) get(ctx context.Context, rawURL, referer, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", accept)
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		resp.Body.Close()
		return nil, &StatusError{Code: resp.StatusCode}
	}
	return resp, nil
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response larger than %d MB", limit>>20)
	}
	return data, nil
}
