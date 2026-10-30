// Package naming builds ordered file names like "003.jpg" and finds where
// numbering should continue in an existing folder.
package naming

import (
	"cmp"
	"fmt"
	"mime"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const minWidth = 3

var (
	// indexPrefix matches "003.jpg" and the "003_name.jpg" names of earlier
	// versions, so numbering continues across both.
	indexPrefix = regexp.MustCompile(`^(\d+)[._]`)
	extByType   = map[string]string{
		"image/jpeg":               "jpg",
		"image/jpg":                "jpg",
		"image/pjpeg":              "jpg",
		"image/png":                "png",
		"image/gif":                "gif",
		"image/webp":               "webp",
		"image/avif":               "avif",
		"image/bmp":                "bmp",
		"image/svg+xml":            "svg",
		"image/tiff":               "tif",
		"image/x-icon":             "ico",
		"image/vnd.microsoft.icon": "ico",
	}
	knownExts = map[string]string{
		"jpg": "jpg", "jpeg": "jpg", "jpe": "jpg", "png": "png", "gif": "gif",
		"webp": "webp", "avif": "avif", "bmp": "bmp", "svg": "svg",
		"tif": "tif", "tiff": "tif", "ico": "ico",
	}
)

// IsImage reports whether a Content-Type header value is an image type.
func IsImage(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	return err == nil && strings.HasPrefix(mediaType, "image/")
}

// ExtFromContentType maps an image Content-Type to a file extension without
// the dot. It returns "" for unknown or non-image types.
func ExtFromContentType(contentType string) string {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	return extByType[strings.ToLower(mediaType)]
}

// ExtFromURL returns the normalized image extension of the URL's path, or ""
// if the path has no known image extension.
func ExtFromURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	ext := strings.TrimPrefix(path.Ext(u.Path), ".")
	return knownExts[strings.ToLower(ext)]
}

// PadWidth returns how many digits to zero-pad to so that every index up to
// last sorts correctly, with a minimum of three.
func PadWidth(last int) int {
	return max(minWidth, len(strconv.Itoa(last)))
}

// BuildName formats an ordered file name such as "003.jpg".
func BuildName(index, width int, ext string) string {
	return fmt.Sprintf("%0*d.%s", width, index, ext)
}

// NextIndex returns the index after the highest numbered name, or 1 if none
// is numbered.
func NextIndex(names []string) int {
	highest := 0
	for _, name := range names {
		if n, ok := Index(name); ok && n > highest {
			highest = n
		}
	}
	return highest + 1
}

// Index returns the number a name starts with, as in "003.jpg" or
// "003_page.jpg".
func Index(name string) (int, bool) {
	m := indexPrefix.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// SortByIndex orders names by their number, so 1000.jpg follows 999.jpg even
// though it sorts first as text. Names without a number go last.
func SortByIndex(names []string) {
	slices.SortStableFunc(names, func(a, b string) int {
		ia, okA := Index(a)
		ib, okB := Index(b)
		switch {
		case okA && okB && ia != ib:
			return cmp.Compare(ia, ib)
		case okA != okB:
			if okA {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
}

// NextIndexInDir applies NextIndex to the files in dir. A missing directory
// starts at 1.
func NextIndexInDir(dir string) (int, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return 1, nil
	}
	if err != nil {
		return 0, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return NextIndex(names), nil
}
