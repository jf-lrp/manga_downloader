// Package sites holds per-site knowledge: which pages need the browser, where
// the reader's images are, and how to make the page load all of them.
package sites

import (
	"context"
	"net/url"
	"slices"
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

// registered lists the site adapters, checked in order. Generic handles
// everything else.
var registered []Adapter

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
// "comix" matches comix.to, www.comix.to and comix.cc but not notcomix.to.
func hasLabel(host, label string) bool {
	return slices.Contains(strings.Split(strings.ToLower(host), "."), label)
}
