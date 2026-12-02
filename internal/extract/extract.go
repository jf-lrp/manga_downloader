// Package extract finds image URLs in an HTML document, in the order they
// appear on the page.
package extract

import (
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/jf-lrp/manga_downloader/internal/naming"
)

// lazyAttrs hold the real image URL on lazy-loaded <img> tags, whose src is
// often only a placeholder. They are checked before srcset and src.
var lazyAttrs = []string{"data-src", "data-lazy-src", "data-original"}

var (
	cssURL           = regexp.MustCompile(`url\(\s*(['"]?)([^'")]+?)\s*(['"]?)\s*\)`)
	srcsetDescriptor = regexp.MustCompile(`(\s\d+(?:\.\d+)?[wx])\s*,`)
	srcsetSeparator  = regexp.MustCompile(`,\s+|\n`)
)

// Options controls what Images collects.
type Options struct {
	// Scope is a CSS selector; only images inside its matches are returned,
	// in document order. Matching each page slot of a reader leaves out
	// anything else inside the reader, such as comments. Empty means the
	// whole document.
	Scope string
	// CSSBackgrounds also collects background images from style attributes
	// and <style> blocks. They are mostly decoration, so it is off by default.
	CSSBackgrounds bool
}

// Images returns the absolute image URLs in r, top to bottom and without
// duplicates. Relative URLs resolve against <base href> or pageURL.
func Images(r io.Reader, pageURL string, opts Options) ([]string, error) {
	doc, err := goquery.NewDocumentFromReader(r)
	if err != nil {
		return nil, fmt.Errorf("parse HTML: %w", err)
	}
	base, err := url.Parse(pageURL)
	if err != nil {
		return nil, fmt.Errorf("parse page URL: %w", err)
	}
	if href, ok := doc.Find("base[href]").First().Attr("href"); ok {
		if b, err := base.Parse(strings.TrimSpace(href)); err == nil {
			base = b
		}
	}

	roots := doc.Selection
	if opts.Scope != "" {
		roots = doc.Find(opts.Scope)
		if roots.Length() == 0 {
			return nil, fmt.Errorf("no element matches %q", opts.Scope)
		}
	}

	var refs []string
	visit := func(_ int, s *goquery.Selection) {
		switch goquery.NodeName(s) {
		case "img":
			// Images inside <picture> are handled with their <source> siblings.
			if s.ParentsFiltered("picture").Length() == 0 {
				refs = append(refs, imgRef(s))
			}
		case "picture":
			refs = append(refs, pictureRef(s))
		case "style":
			if opts.CSSBackgrounds {
				refs = append(refs, styleSheetURLs(s.Text())...)
			}
		}
		if style, ok := s.Attr("style"); ok && opts.CSSBackgrounds {
			refs = append(refs, backgroundURLs(style)...)
		}
	}
	roots.Each(func(_ int, root *goquery.Selection) {
		visit(0, root)
		root.Find("*").Each(visit)
	})

	urls := make([]string, 0, len(refs))
	for _, ref := range refs {
		urls = append(urls, resolve(base, ref))
	}
	return OrderedUnique(urls), nil
}

// Title returns the trimmed <title> text of an HTML document, or "".
func Title(r io.Reader) string {
	doc, err := goquery.NewDocumentFromReader(r)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(doc.Find("title").First().Text())
}

// OrderedUnique drops empty strings and repeats, keeping each URL at the
// position where it first appears.
func OrderedUnique(urls []string) []string {
	seen := make(map[string]bool, len(urls))
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return out
}

// PickLargest returns the URL of the widest or densest srcset candidate. A
// candidate without a descriptor counts as 1x; ties keep the first.
func PickLargest(srcset string) string {
	best, bestScore := "", -1.0
	normalized := srcsetDescriptor.ReplaceAllString(srcset, "$1\n")
	for _, candidate := range srcsetSeparator.Split(normalized, -1) {
		fields := strings.Fields(strings.Trim(candidate, " ,"))
		if len(fields) == 0 {
			continue
		}
		score := 1.0
		if len(fields) > 1 {
			d := fields[len(fields)-1]
			if v, err := strconv.ParseFloat(d[:len(d)-1], 64); err == nil {
				score = v
			}
		}
		if score > bestScore {
			best, bestScore = fields[0], score
		}
	}
	return best
}

func imgRef(s *goquery.Selection) string {
	for _, attr := range lazyAttrs {
		if v := strings.TrimSpace(s.AttrOr(attr, "")); v != "" && !isInline(v) {
			return v
		}
	}
	for _, attr := range []string{"data-srcset", "srcset"} {
		if v := PickLargest(s.AttrOr(attr, "")); v != "" && !isInline(v) {
			return v
		}
	}
	return s.AttrOr("src", "")
}

// pictureRef returns the image the browser would most likely pick: the first
// <source> with a srcset, or the fallback <img>.
func pictureRef(s *goquery.Selection) string {
	ref := ""
	s.Find("source").EachWithBreak(func(_ int, src *goquery.Selection) bool {
		for _, attr := range []string{"data-srcset", "srcset"} {
			if v := PickLargest(src.AttrOr(attr, "")); v != "" && !isInline(v) {
				ref = v
				return false
			}
		}
		return true
	})
	if ref == "" {
		ref = imgRef(s.Find("img").First())
	}
	return ref
}

// backgroundURLs returns url() values from background declarations in an
// inline style attribute.
func backgroundURLs(style string) []string {
	var out []string
	for _, decl := range strings.Split(style, ";") {
		prop, value, ok := strings.Cut(decl, ":")
		if ok && strings.HasPrefix(strings.ToLower(strings.TrimSpace(prop)), "background") {
			out = append(out, cssURLs(value)...)
		}
	}
	return out
}

// styleSheetURLs returns url() values from a <style> block that look like
// images, so fonts and other assets are left out.
func styleSheetURLs(css string) []string {
	var out []string
	for _, u := range cssURLs(css) {
		if naming.ExtFromURL(u) != "" {
			out = append(out, u)
		}
	}
	return out
}

func cssURLs(css string) []string {
	var out []string
	for _, m := range cssURL.FindAllStringSubmatch(css, -1) {
		out = append(out, m[2])
	}
	return out
}

func isInline(ref string) bool {
	lower := strings.ToLower(ref)
	return strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "blob:")
}

// resolve makes ref absolute, dropping the fragment. It returns "" for
// anything that is not an http(s) URL, such as data:, blob: or javascript:.
func resolve(base *url.URL, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || isInline(ref) {
		return ""
	}
	u, err := base.Parse(ref)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	u.Fragment = ""
	return u.String()
}
