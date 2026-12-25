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
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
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

const (
	maxDirNameRunes = 100
	// Version tags and link ids are capped well below that, so the folder
	// name keeps its closing bracket.
	maxTagRunes    = 40
	maxLinkIDRunes = 24
)

var (
	reservedDeviceNames = map[string]struct{}{
		"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
		"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
		"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
		"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
		"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
	}
	trailingSiteSuffixRe = regexp.MustCompile(`(?i)\s*[-–—|:·]\s*(?:MangaFire(?:\.to)?|Comix(?:\.(?:to|li))?|MangaDex|Mangakakalot|Read\s+(?:Manga\s+)?Online\b.*)$`)
	unitSepRe            = regexp.MustCompile(`(?i)^(.+?)\s*[-–—|:·]\s*((?:Chapter|Ch\.?|Volume|Vol\.?|Episode|Ep\.?)\s*\d+(?:\.\d+)?(?:\s*[-–—:·].*)?)$`)
	unitSpaceRe          = regexp.MustCompile(`(?i)^(.+?)\s+((?:Chapter|Ch\.?|Volume|Vol\.?|Episode|Ep\.?)\s*\d+(?:\.\d+)?)$`)
	unitOnlyRe           = regexp.MustCompile(`(?i)^((?:Chapter|Ch\.?|Volume|Vol\.?|Episode|Ep\.?)\s*\d+(?:\.\d+)?)(?:\s*[-–—:·].*)?$`)
	unitPartsRe          = regexp.MustCompile(`(?i)^(Chapter|Ch\.?|Volume|Vol\.?|Episode|Ep\.?)\s*(\d+(?:\.\d+)?)`)
	idPrefixRe           = regexp.MustCompile(`^[a-zA-Z0-9]*[0-9][a-zA-Z0-9]*-(.+)$`)
	idSuffixDotRe        = regexp.MustCompile(`^(.+)\.[a-zA-Z0-9]*[0-9][a-zA-Z0-9]*$`)
	urlUnitKindRe        = regexp.MustCompile(`(?i)^(chapter|ch|volume|vol|episode|ep)[-._ ]?(\d+(?:\.\d+)?)(?:-.*)?$`)
	linkIDRe             = regexp.MustCompile(`^(\d+)-`)
	urlNumberOnlyRe      = regexp.MustCompile(`^\d+(?:\.\d+)?$`)
	urlContainerSegs     = map[string]struct{}{
		"title": {}, "manga": {}, "series": {}, "comic": {}, "comics": {}, "read": {},
	}
)

// IsReservedName reports whether name's stem (before any extension, after
// trimming trailing dots and spaces) is a Windows reserved device name.
func IsReservedName(name string) bool {
	trimmed := strings.TrimRight(name, ". ")
	base, _, _ := strings.Cut(trimmed, ".")
	_, ok := reservedDeviceNames[strings.ToUpper(base)]
	return ok
}

// SafeDirName sanitizes raw into a valid Windows directory name by replacing
// illegal characters and control chars with spaces, collapsing whitespace,
// trimming trailing dots/spaces, escaping reserved device names, and capping
// the length at 100 runes.
func SafeDirName(raw string) string {
	mapped := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			return ' '
		}
		return r
	}, raw)

	s := strings.Join(strings.Fields(mapped), " ")
	s = strings.TrimRight(s, ". ")
	if runes := []rune(s); len(runes) > maxDirNameRunes {
		s = strings.TrimRight(string(runes[:maxDirNameRunes]), ". ")
	}
	if s == "" {
		return ""
	}

	if IsReservedName(s) {
		if runes := []rune(s); len(runes) >= maxDirNameRunes {
			s = strings.TrimRight(string(runes[:maxDirNameRunes-1]), ". ")
		}
		s = "_" + s
	}
	return s
}

// ParseChapterTitle extracts sanitized series and unit (e.g. "Chapter 1",
// "Volume 2") folder names from a page title, falling back to pageURL path
// segments when the title lacks a series or unit name.
func ParseChapterTitle(title, pageURL string) (series, unit string) {
	cleaned := strings.TrimSpace(title)
	for cleaned != "" {
		next := strings.TrimSpace(trailingSiteSuffixRe.ReplaceAllString(cleaned, ""))
		if next == cleaned {
			break
		}
		cleaned = next
	}

	switch {
	case unitSepRe.MatchString(cleaned):
		m := unitSepRe.FindStringSubmatch(cleaned)
		series = strings.TrimSpace(m[1])
		unit = normalizeUnit(m[2])
	case unitSpaceRe.MatchString(cleaned):
		m := unitSpaceRe.FindStringSubmatch(cleaned)
		series = strings.TrimSpace(m[1])
		unit = normalizeUnit(m[2])
	case unitOnlyRe.MatchString(cleaned):
		unit = normalizeUnit(cleaned)
	default:
		series = cleaned
	}

	if series == "" || isGenericSiteName(series) || unit == "" {
		urlSeries, urlUnit := parsePageURL(pageURL)
		if series == "" || isGenericSiteName(series) {
			if urlSeries != "" {
				series = urlSeries
			} else if isGenericSiteName(series) {
				series = ""
			}
		}
		if unit == "" && urlUnit != "" {
			unit = urlUnit
		}
	}

	return SafeDirName(series), SafeDirName(unit)
}

// ChapterDir resolves the target directory for a chapter according to mode:
// "" or "none" returns baseDir; "series" nests under series; "nested" nests
// under series/unit (or whichever is non-empty).
func ChapterDir(baseDir, mode, title, pageURL string) string {
	switch mode {
	case "", "none":
		return baseDir
	case "series":
		series, _ := ParseChapterTitle(title, pageURL)
		if series != "" {
			return filepath.Join(baseDir, series)
		}
		return baseDir
	case "nested":
		series, unit := ParseChapterTitle(title, pageURL)
		switch {
		case series != "" && unit != "":
			return filepath.Join(baseDir, series, unit)
		case series != "":
			return filepath.Join(baseDir, series)
		case unit != "":
			return filepath.Join(baseDir, unit)
		default:
			return baseDir
		}
	default:
		return baseDir
	}
}

// NestedDir splits the folder ChapterDir picks for "nested" into its parent
// and the chapter or volume name, which is "" if the page names none.
func NestedDir(baseDir, title, pageURL string) (parent, unit string) {
	series, unit := ParseChapterTitle(title, pageURL)
	return filepath.Join(baseDir, series), unit
}

// VersionName returns the folder name for one version of unit, such as
// "Chapter 1202 [JA]", or "Chapter 1202 [JA 4nror0j]" with a link id. It is
// just unit when tag and id are empty or hold nothing usable.
func VersionName(unit, tag, id string) string {
	label := strings.TrimSpace(cleanLabel(tag, maxTagRunes) + " " + id)
	if label == "" {
		return unit
	}
	return unit + " [" + label + "]"
}

// IsVersionOf reports whether name is unit's folder or a tagged version of it.
func IsVersionOf(name, unit string) bool {
	if len(name) < len(unit) || !strings.EqualFold(name[:len(unit)], unit) {
		return false
	}
	rest := name[len(unit):]
	return rest == "" || strings.HasPrefix(rest, " [") && strings.HasSuffix(rest, "]")
}

// LinkID returns a short id for a page link: its last path segment, or only
// the leading number of one like "11963002-chapter-1201".
func LinkID(pageURL string) string {
	key := LinkKey(pageURL)
	id := key[strings.LastIndex(key, "/")+1:]
	if m := linkIDRe.FindStringSubmatch(id); m != nil {
		id = m[1]
	}
	return cleanLabel(id, maxLinkIDRunes)
}

// LinkKey identifies a page by its path alone, so a link still matches after
// its site moves to another address or it is pasted with a query.
func LinkKey(pageURL string) string {
	u, err := url.Parse(pageURL)
	if err != nil {
		return pageURL
	}
	return strings.Trim(u.Path, "/")
}

// cleanLabel makes text from a site safe to put in a folder name's brackets.
func cleanLabel(raw string, maxRunes int) string {
	s := SafeDirName(strings.Map(func(r rune) rune {
		switch {
		case r == '[':
			return '('
		case r == ']':
			return ')'
		case unicode.IsPrint(r), unicode.IsSpace(r):
			return r
		}
		// Invisible characters, such as those that reverse the text direction.
		return -1
	}, raw))
	if runes := []rune(s); len(runes) > maxRunes {
		s = strings.TrimRight(string(runes[:maxRunes]), ". ")
	}
	return s
}

func isGenericSiteName(s string) bool {
	return strings.EqualFold(s, "MangaFire") || strings.EqualFold(s, "Comix")
}

func normalizeUnit(raw string) string {
	m := unitPartsRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return ""
	}
	kind := strings.ToLower(strings.TrimSuffix(m[1], "."))
	switch kind {
	case "ch", "chapter":
		kind = "Chapter"
	case "vol", "volume":
		kind = "Volume"
	case "ep", "episode":
		kind = "Episode"
	default:
		return ""
	}
	return kind + " " + m[2]
}

func parsePageURL(rawURL string) (series, unit string) {
	if rawURL == "" {
		return "", ""
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", ""
	}
	rawSegs := strings.Split(strings.Trim(u.Path, "/"), "/")
	segs := make([]string, 0, len(rawSegs))
	for _, s := range rawSegs {
		if s != "" {
			segs = append(segs, s)
		}
	}
	if len(segs) == 0 {
		return "", ""
	}

	// Extract series slug: prefer segment immediately following a container segment.
	seriesIdx := -1
	for i, seg := range segs {
		if _, ok := urlContainerSegs[strings.ToLower(seg)]; ok && i+1 < len(segs) {
			seriesIdx = i + 1
			break
		}
	}
	if seriesIdx == -1 {
		for i, seg := range segs {
			low := strings.ToLower(seg)
			if _, isContainer := urlContainerSegs[low]; isContainer {
				continue
			}
			if len(low) == 2 && !strings.ContainsAny(low, "0123456789") {
				continue
			}
			if extractUnitFromSegment(seg) != "" || isUnitLabel(low) {
				continue
			}
			seriesIdx = i
			break
		}
	}
	if seriesIdx != -1 {
		series = slugToTitle(segs[seriesIdx])
	}

	// Extract unit from URL segments (right-to-left).
	for i := len(segs) - 1; i >= 0; i-- {
		if u := extractUnitFromSegment(segs[i]); u != "" {
			unit = u
			break
		}
		if i > 0 && isUnitLabel(segs[i-1]) && urlNumberOnlyRe.MatchString(segs[i]) {
			unit = normalizeUnit(segs[i-1] + " " + segs[i])
			break
		}
	}
	return series, unit
}

func extractUnitFromSegment(seg string) string {
	cleaned := stripIDPrefix(seg)
	m := urlUnitKindRe.FindStringSubmatch(cleaned)
	if m == nil {
		return ""
	}
	return normalizeUnit(m[1] + " " + m[2])
}

func isUnitLabel(seg string) bool {
	switch strings.ToLower(seg) {
	case "chapter", "ch", "volume", "vol", "episode", "ep":
		return true
	default:
		return false
	}
}

func stripIDPrefix(seg string) string {
	if m := idPrefixRe.FindStringSubmatch(seg); m != nil {
		return m[1]
	}
	return seg
}

func slugToTitle(seg string) string {
	if decoded, err := url.PathUnescape(seg); err == nil {
		seg = decoded
	}
	if m := idSuffixDotRe.FindStringSubmatch(seg); m != nil {
		seg = m[1]
	}
	seg = stripIDPrefix(seg)
	seg = strings.ReplaceAll(seg, "-", " ")
	seg = strings.ReplaceAll(seg, "_", " ")
	words := strings.Fields(seg)
	for i, w := range words {
		runes := []rune(w)
		runes[0] = unicode.ToUpper(runes[0])
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}
