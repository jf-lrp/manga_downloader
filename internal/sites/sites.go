// Package sites holds per-site knowledge: which pages need the browser, where
// the reader's images are, and how to make the page load all of them.
package sites

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jf-lrp/manga_downloader/internal/browser"
)

// Adapter handles the pages of one site.
type Adapter interface {
	// Name is shown in the UI and in error messages.
	Name() string
	// Match reports whether the adapter handles pages on host.
	Match(host string) bool
	// NeedsBrowser reports whether the site only shows its images after
	// running JavaScript, so a plain HTML fetch cannot work.
	NeedsBrowser() bool
	// Container is a CSS selector for the elements that hold the page
	// images, read in document order, or "" for the whole page.
	Container() string
	// LoadAll makes an opened page load every image, for example by
	// scrolling or stepping through a paged reader. Readers that drop pages
	// from the DOM again return the image URLs they collected, in reading
	// order; the rest return nil and the images are read from the HTML.
	LoadAll(ctx context.Context, p *browser.Page) ([]string, error)
}

// SeriesItem is one chapter or volume entry listed on a series page.
type SeriesItem struct {
	Kind   string `json:"kind"`            // "chapter" or "volume"
	Number string `json:"number"`          // e.g. "79", "60.5", "6"
	Label  string `json:"label"`           // e.g. "Ch. 79", "Volume 6"
	Title  string `json:"title,omitempty"` // optional chapter subtitle
	Group  string `json:"group,omitempty"` // optional scanlator group or uploader
	// Lang is the lowercase site language code, such as "en" or "pt-br", and
	// Language its display name. Both are empty when the site shows none.
	Lang     string `json:"lang,omitempty"`
	Language string `json:"language,omitempty"`
	// Type is TypeOfficial, TypeUnofficial, or "" when unknown.
	Type string `json:"type,omitempty"`
	URL  string `json:"url"`
}

// Values of SeriesItem.Type.
const (
	TypeOfficial   = "official"
	TypeUnofficial = "unofficial"
)

// SeriesInfo holds the chapters and/or volumes discovered on a series page.
type SeriesInfo struct {
	Site     string       `json:"site"`
	Title    string       `json:"title"`
	URL      string       `json:"url"`
	Chapters []SeriesItem `json:"chapters"`
	Volumes  []SeriesItem `json:"volumes"`
	// Warning says why the lists are incomplete, or is empty when they hold
	// everything the site has.
	Warning string `json:"warning,omitempty"`
}

// SeriesUpdate carries items found while a series page is still being read.
type SeriesUpdate struct {
	// Title is the series title, once known.
	Title string `json:"title,omitempty"`
	// Items are the entries found since the previous update.
	Items []SeriesItem `json:"items"`
	// Total is how many entries the site lists in all, or 0 if unknown.
	Total int `json:"total"`
}

type seriesUpdateKey struct{}

// WithSeriesUpdates attaches fn to ctx so ListSeries can hand over items as
// it finds them. If fn is nil, ctx is returned unchanged.
func WithSeriesUpdates(ctx context.Context, fn func(SeriesUpdate)) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, seriesUpdateKey{}, fn)
}

// ReportSeries passes u to the function stored in ctx, if any.
func ReportSeries(ctx context.Context, u SeriesUpdate) {
	if fn, ok := ctx.Value(seriesUpdateKey{}).(func(SeriesUpdate)); ok {
		fn(u)
	}
}

// SeriesLister is implemented by adapters that can list chapters/volumes
// from a manga's series/title page.
type SeriesLister interface {
	IsSeriesURL(pageURL string) bool
	ListSeries(ctx context.Context, p *browser.Page) (SeriesInfo, error)
}

// IsSeriesURL reports whether rawURL points to a supported manga series page.
func IsSeriesURL(rawURL string) bool {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return false
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	if sl, ok := For(s).(SeriesLister); ok {
		return sl.IsSeriesURL(s)
	}
	return false
}

// SortSeriesItems sorts items in ascending numerical order by Number, falling
// back to string comparison when non-numeric.
func SortSeriesItems(items []SeriesItem) {
	slices.SortStableFunc(items, func(a, b SeriesItem) int {
		na, errA := strconv.ParseFloat(a.Number, 64)
		nb, errB := strconv.ParseFloat(b.Number, 64)
		switch {
		case errA == nil && errB == nil && na != nb:
			return cmp.Compare(na, nb)
		case (errA == nil) != (errB == nil):
			if errA == nil {
				return -1
			}
			return 1
		default:
			return cmp.Compare(a.Label, b.Label)
		}
	})
}

// ProgressFunc receives granular discovery progress updates during LoadAll:
// done out of total units (pages, slots, or scroll pixels).
type ProgressFunc func(done, total int)

type progressKey struct{}

// WithProgress attaches fn to ctx so site adapters can report granular
// discovery progress. If fn is nil, ctx is returned unchanged.
func WithProgress(ctx context.Context, fn ProgressFunc) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, progressKey{}, fn)
}

// ReportProgress invokes the ProgressFunc stored in ctx, if any.
func ReportProgress(ctx context.Context, done, total int) {
	if ctx == nil {
		return
	}
	if fn, ok := ctx.Value(progressKey{}).(ProgressFunc); ok && fn != nil {
		fn(done, total)
	}
}

// registered lists the site adapters, checked in order. Generic handles
// everything else.
var registered []Adapter

// RegisteredNames returns the names of all registered site adapters.
func RegisteredNames() []string {
	names := make([]string, len(registered))
	for i, a := range registered {
		names[i] = a.Name()
	}
	return names
}

// For returns the adapter for pageURL.
func For(pageURL string) Adapter {
	if u, err := url.Parse(pageURL); err == nil {
		for _, a := range registered {
			if a.Match(u.Hostname()) {
				return a
			}
		}
	}
	return Generic{}
}

// hasLabel reports whether one of host's dot-separated labels is label, so
// "comix" matches comix.li, www.comix.li and comix.cc but not notcomix.li.
func hasLabel(host, label string) bool {
	return slices.Contains(strings.Split(strings.ToLower(host), "."), label)
}
