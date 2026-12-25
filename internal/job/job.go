// Package job runs a download: it collects the images of each page in the
// order given, downloads them concurrently, filters them, and saves the kept
// ones with gapless numbers in page order.
package job

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/jf-lrp/manga_downloader/internal/archive"
	"github.com/jf-lrp/manga_downloader/internal/convert"
	"github.com/jf-lrp/manga_downloader/internal/dedup"
	"github.com/jf-lrp/manga_downloader/internal/extract"
	"github.com/jf-lrp/manga_downloader/internal/fetch"
	"github.com/jf-lrp/manga_downloader/internal/naming"
	"github.com/jf-lrp/manga_downloader/internal/sites"
)

const defaultWorkers = 4

// lookahead bounds how far downloads may run ahead of the next image to be
// saved, so one slow image cannot make the finished ones pile up in memory.
const lookahead = 16

// Options configures where images go and which ones are kept.
type Options struct {
	OutputDir string
	// Workers limits concurrent downloads. Zero means 4.
	Workers int
	// MinBytes, MinWidth and MinHeight skip smaller images. Zero disables.
	MinBytes            int64
	MinWidth, MinHeight int
	// Types lists the extensions to keep, such as "jpg" or "webp". Empty
	// keeps every image type.
	Types []string
	// FolderMode chooses how output folders are organized: ""/"none" saves
	// into OutputDir, "series" into OutputDir/<Series>, and "nested" into
	// OutputDir/<Series>/<Chapter or Volume>.
	FolderMode string
	// Versions maps a page to the tag that sets it apart from other versions
	// of the same chapter. "nested" adds it to the folder name, as in
	// "Chapter 1202 [JA]"; the other modes ignore it.
	Versions map[string]string
	// TargetFormat forces all saved images in a folder to convert to this
	// extension (e.g. "webp"). Empty unifies to the most common type.
	TargetFormat string
	// PackCBZ creates a .cbz archive next to each output folder after saving.
	PackCBZ bool
}

// Discoverer returns the image URLs of one page, in page order.
type Discoverer func(ctx context.Context, pageURL string) ([]string, error)

// Fetcher downloads one image.
type Fetcher func(ctx context.Context, imageURL, referer string) (fetch.Image, error)

// Converter re-encodes image data as the file type ext, such as "jpg".
type Converter func(ctx context.Context, data []byte, ext string) ([]byte, error)

// EventKind says what an Event reports.
type EventKind string

const (
	Discovering EventKind = "discovering"
	Saved       EventKind = "saved"
	Skipped     EventKind = "skipped"
	Failed      EventKind = "failed"
	Converted   EventKind = "converted"
)

// Event reports progress. Link and Links say which of the run's links it is
// about. Done and Total count links while discovering and that link's images
// afterwards. A Converted event replaces the file Previous with File.
type Event struct {
	Kind     EventKind `json:"kind"`
	Link     int       `json:"link"`
	Links    int       `json:"links"`
	Done     int       `json:"done"`
	Total    int       `json:"total"`
	URL      string    `json:"url"`
	Dir      string    `json:"dir,omitempty"`
	File     string    `json:"file,omitempty"`
	Previous string    `json:"previous,omitempty"`
	Reason   string    `json:"reason,omitempty"`
}

// Problem is an image or page that was skipped or failed, with the reason.
type Problem struct {
	URL    string `json:"url"`
	Reason string `json:"reason"`
}

// Result summarizes a finished or cancelled run.
type Result struct {
	Found       int       `json:"found"`
	Saved       []string  `json:"saved"`
	Skipped     []Problem `json:"skipped"`
	Failed      []Problem `json:"failed"`
	FailedPages []string  `json:"failedPages,omitempty"`
	OutputDirs  []string  `json:"outputDirs,omitempty"`
	Archives    []string  `json:"archives,omitempty"`
	// Unmeasured counts kept images whose pixel size could not be read (for
	// example AVIF), so the minimum width and height did not apply to them.
	Unmeasured int `json:"unmeasured"`
	// NotConverted lists saved files left in their original type because
	// they could not be converted to the run's common type.
	NotConverted []Problem `json:"notConverted"`
}

// Job holds what a run needs. Discover, Fetch and Convert are swappable so
// the browser can replace plain HTTP and Go's encoders.
type Job struct {
	Opts     Options
	Discover Discoverer
	// Title returns the discovered page title for folder naming. Optional.
	Title func(pageURL string) string
	Fetch Fetcher
	// Convert unifies a run's file types. Nil leaves files as downloaded.
	Convert Converter
	// ExistingHashes and RecordHashes enable duplicate-free resume per folder.
	ExistingHashes func(dir string) map[string]bool
	RecordHashes   func(dir string, hashes []string) error
	// FolderSource and RecordSource read and note which page a "nested" folder
	// belongs to, so that two versions of a chapter do not share one. Nil
	// turns this off.
	FolderSource func(dir string) string
	RecordSource func(dir, pageURL string) error
	OnEvent      func(Event)
}

// NewStatic returns a Job that reads pages as plain HTML.
func NewStatic(opts Options, client *fetch.Client, extractOpts extract.Options) *Job {
	return &Job{
		Opts: opts,
		Discover: func(ctx context.Context, pageURL string) ([]string, error) {
			body, finalURL, err := client.Page(ctx, pageURL)
			if err != nil {
				return nil, err
			}
			return extract.Images(bytes.NewReader(body), finalURL, extractOpts)
		},
		Fetch: client.Image,
		Convert: func(_ context.Context, data []byte, ext string) ([]byte, error) {
			return convert.To(data, ext)
		},
	}
}

type item struct {
	url, referer string
}

type outcome struct {
	index int
	img   fetch.Image
	err   error
}

type dirRun struct {
	dir            string
	next           int
	startWidth     int
	saved          []string
	savedIdx       []int
	seen           map[string]bool
	existingHashes map[string]bool
	newHashes      []string
	// source is the page a "nested" chapter folder is for; "" in folders that
	// take several pages. claimed says one of its images is in the folder.
	source  string
	claimed bool
}

// Run processes pages in order and returns a summary. Each link is read and
// its images saved before the next link is read, so only one link's images
// are held at a time. On cancellation it returns what was saved so far along
// with ctx.Err().
func (j *Job) Run(ctx context.Context, pages []string) (Result, error) {
	opts := j.Opts
	if opts.Workers <= 0 {
		opts.Workers = defaultWorkers
	}
	types := normalizeTypes(opts.Types)
	targetFormat := ""
	if tf := normalizeTypes([]string{opts.TargetFormat}); len(tf) > 0 {
		targetFormat = tf[0]
	}

	var res Result
	dirsByPath := make(map[string]*dirRun)
	var dirOrder []*dirRun
	defer func() {
		if j.RecordHashes == nil {
			return
		}
		for _, dr := range dirOrder {
			if len(dr.newHashes) > 0 {
				_ = j.RecordHashes(dr.dir, dr.newHashes)
			}
		}
	}()
	getDirRun := func(dir string) (*dirRun, error) {
		if dr, ok := dirsByPath[dir]; ok {
			return dr, nil
		}
		next, err := naming.NextIndexInDir(dir)
		if err != nil {
			return nil, fmt.Errorf("read output folder: %w", err)
		}
		var existing map[string]bool
		if j.ExistingHashes != nil {
			existing = j.ExistingHashes(dir)
		}
		dr := &dirRun{
			dir:            dir,
			next:           next,
			startWidth:     naming.PadWidth(next),
			seen:           make(map[string]bool),
			existingHashes: existing,
		}
		dirsByPath[dir] = dr
		dirOrder = append(dirOrder, dr)
		return dr, nil
	}

	if opts.FolderMode == "" || opts.FolderMode == "none" {
		if _, err := getDirRun(opts.OutputDir); err != nil {
			return res, err
		}
	}

	for i, page := range pages {
		if ctx.Err() != nil {
			break
		}
		j.emit(Event{Kind: Discovering, Link: i + 1, Links: len(pages), Done: 0, Total: 0, URL: page})
		dctx := sites.WithProgress(ctx, func(done, total int) {
			j.emit(Event{Kind: Discovering, Link: i + 1, Links: len(pages), Done: done, Total: total, URL: page})
		})
		urls, err := j.Discover(dctx, page)
		if errors.Is(err, context.Canceled) {
			break
		}
		if err != nil {
			res.Failed = append(res.Failed, Problem{page, "page: " + err.Error()})
			res.FailedPages = append(res.FailedPages, page)
			continue
		}
		title := ""
		if j.Title != nil {
			title = j.Title(page)
		}
		targetDir := naming.ChapterDir(opts.OutputDir, opts.FolderMode, title, page)
		source := ""
		if opts.FolderMode == "nested" {
			// Pages without a chapter name share the series folder, which
			// belongs to no single page.
			if parent, unit := naming.NestedDir(opts.OutputDir, title, page); unit != "" {
				targetDir = j.versionDir(parent, unit, page)
				source = page
			}
		}
		dr, err := getDirRun(targetDir)
		if err != nil {
			return res, err
		}
		dr.source = source
		var items []item
		for _, u := range urls {
			if !dr.seen[u] {
				dr.seen[u] = true
				items = append(items, item{url: u, referer: page})
			}
		}
		res.Found += len(items)
		if len(items) == 0 {
			continue
		}
		var created []string
		if source != "" {
			created = missingDirs(dr.dir, opts.OutputDir)
		}
		if err := os.MkdirAll(dr.dir, 0o755); err != nil {
			return res, fmt.Errorf("create output folder: %w", err)
		}
		j.save(ctx, i+1, len(pages), items, dr, opts, types, &res)
		if source != "" && !dr.claimed {
			// Nothing was kept, so leave no empty folder and let another
			// version of the chapter start fresh under this name.
			for _, dir := range created {
				_ = os.Remove(dir)
			}
			delete(dirsByPath, dr.dir)
		}
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	for _, dr := range dirOrder {
		if len(dr.saved) == 0 {
			continue
		}
		j.widenDir(dr, &res)
		j.unifyDir(ctx, dr, targetFormat, &res)
		if err := ctx.Err(); err != nil {
			return res, err
		}
		res.OutputDirs = append(res.OutputDirs, dr.dir)
		if opts.PackCBZ {
			dest := filepath.Join(filepath.Dir(dr.dir), archive.DefaultCBZName(dr.dir))
			if err := archive.PackCBZ(dr.dir, dest); err != nil {
				res.Failed = append(res.Failed, Problem{dr.dir, "cbz: " + err.Error()})
			} else {
				res.Archives = append(res.Archives, dest)
			}
		}
	}
	return res, nil
}

// versionDir returns the folder in parent for page's version of unit. A page
// keeps the folder it was saved to before, even if its tag has changed since.
// Otherwise it gets the tagged name, with an id from the link added if that
// folder belongs to another page. A folder with no recorded source, as older
// versions left them, counts as this page's.
func (j *Job) versionDir(parent, unit, page string) string {
	tag := j.Opts.Versions[page]
	dir := filepath.Join(parent, naming.VersionName(unit, tag, ""))
	if j.FolderSource == nil {
		return dir
	}
	key := naming.LinkKey(page)
	source := j.FolderSource(dir)
	if source != "" && naming.LinkKey(source) == key {
		return dir
	}
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		if !e.IsDir() || !naming.IsVersionOf(e.Name(), unit) {
			continue
		}
		own := filepath.Join(parent, e.Name())
		if s := j.FolderSource(own); s != "" && naming.LinkKey(s) == key {
			return own
		}
	}
	if source == "" {
		return dir
	}
	id := naming.LinkID(page)
	if id != "" {
		dir = filepath.Join(parent, naming.VersionName(unit, tag, id))
		if j.FolderSource(dir) == "" {
			return dir
		}
	}
	// Links like /en/chapter-1 and /ja/chapter-1 have the same id.
	hash := dedup.SHA256Hex([]byte(key))[:8]
	return filepath.Join(parent, naming.VersionName(unit, tag, strings.TrimSpace(id+" "+hash)))
}

// claim notes that dr's folder holds an image of its page. It is saved right
// away, so the next link sees it and a crash does not lose it.
func (j *Job) claim(dr *dirRun) {
	if dr.claimed {
		return
	}
	dr.claimed = true
	if dr.source != "" && j.RecordSource != nil {
		_ = j.RecordSource(dr.dir, dr.source)
	}
}

// missingDirs lists dir and its parents below root that do not exist yet,
// deepest first.
func missingDirs(dir, root string) []string {
	var missing []string
	root = filepath.Clean(root)
	for dir != root {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			break
		}
		missing = append(missing, dir)
		dir = filepath.Dir(dir)
	}
	return missing
}

// save downloads the items of link (1-based, of links) and writes the kept
// ones numbered from dr.next, in page order.
func (j *Job) save(ctx context.Context, link, links int, items []item, dr *dirRun, opts Options, types []string, res *Result) {
	results := make(chan outcome)
	window := make(chan struct{}, lookahead)
	go j.download(ctx, items, opts.Workers, window, results)

	// Downloads finish in any order; hold each one until everything before
	// it is done, so numbers follow page order and files appear in order.
	pending := make(map[int]outcome)
	done := 0
	for o := range results {
		pending[o.index] = o
		for {
			o, ok := pending[done]
			if !ok {
				break
			}
			delete(pending, done)
			done++
			<-window
			if errors.Is(o.err, context.Canceled) {
				continue
			}
			ev := Event{Link: link, Links: links, Done: done, Total: len(items), URL: items[o.index].url, Dir: dr.dir}
			if o.err != nil {
				ev.Kind, ev.Reason = Failed, o.err.Error()
			} else {
				ext, skip, unmeasured := check(o.img, ev.URL, opts, types)
				if skip != "" {
					ev.Kind, ev.Reason = Skipped, skip
				} else if sum := dedup.SHA256Hex(o.img.Data); dr.existingHashes[sum] {
					ev.Kind, ev.Reason = Skipped, "already saved in folder"
					j.claim(dr)
				} else {
					name := naming.BuildName(dr.next, dr.startWidth, ext)
					if err := writeFile(dr.dir, name, o.img.Data); err != nil {
						ev.Kind, ev.Reason = Failed, "save: "+err.Error()
					} else {
						dr.next++
						ev.Kind, ev.File = Saved, name
						dr.saved = append(dr.saved, name)
						dr.savedIdx = append(dr.savedIdx, len(res.Saved))
						dr.newHashes = append(dr.newHashes, sum)
						j.claim(dr)
						res.Saved = append(res.Saved, name)
						if unmeasured {
							res.Unmeasured++
						}
					}
				}
			}
			switch ev.Kind {
			case Failed:
				res.Failed = append(res.Failed, Problem{ev.URL, ev.Reason})
			case Skipped:
				res.Skipped = append(res.Skipped, Problem{ev.URL, ev.Reason})
			}
			j.emit(ev)
		}
	}
}

// widenDir renames plain numbered files to a wider number if the run went past
// what its starting width holds, such as 999.jpg followed by 1000.jpg, so
// they still sort in order.
func (j *Job) widenDir(dr *dirRun, res *Result) {
	if len(dr.saved) == 0 {
		return
	}
	last, _ := naming.Index(dr.saved[len(dr.saved)-1])
	wide := naming.PadWidth(last)
	if wide == dr.startWidth {
		return
	}
	savedSet := make(map[string]bool, len(dr.saved))
	for _, name := range dr.saved {
		savedSet[name] = true
	}
	if entries, err := os.ReadDir(dr.dir); err == nil {
		var existing []string
		for _, e := range entries {
			if e.IsDir() || savedSet[e.Name()] {
				continue
			}
			if isNarrowPlainNumbered(e.Name(), wide) {
				existing = append(existing, e.Name())
			}
		}
		naming.SortByIndex(existing)
		for _, name := range existing {
			n, ok := naming.Index(name)
			if !ok {
				continue
			}
			renamed := naming.BuildName(n, wide, fileExt(name))
			if _, err := os.Stat(filepath.Join(dr.dir, renamed)); err == nil {
				continue
			}
			if err := os.Rename(filepath.Join(dr.dir, name), filepath.Join(dr.dir, renamed)); err != nil {
				continue
			}
			j.emit(Event{Kind: Converted, Done: 0, Total: len(dr.saved), Dir: dr.dir, File: renamed, Previous: name})
		}
	}
	for i, name := range dr.saved {
		n, ok := naming.Index(name)
		if !ok {
			continue
		}
		renamed := naming.BuildName(n, wide, fileExt(name))
		if _, err := os.Stat(filepath.Join(dr.dir, renamed)); err == nil {
			continue
		}
		if err := os.Rename(filepath.Join(dr.dir, name), filepath.Join(dr.dir, renamed)); err != nil {
			continue
		}
		dr.saved[i] = renamed
		res.Saved[dr.savedIdx[i]] = renamed
		j.emit(Event{Kind: Converted, Done: i + 1, Total: len(dr.saved), Dir: dr.dir, File: renamed, Previous: name})
	}
}

func isNarrowPlainNumbered(name string, wide int) bool {
	ext := filepath.Ext(name)
	if ext == "" {
		return false
	}
	stem := strings.TrimSuffix(name, ext)
	if len(stem) == 0 || len(stem) >= wide {
		return false
	}
	for i := 0; i < len(stem); i++ {
		if stem[i] < '0' || stem[i] > '9' {
			return false
		}
	}
	return true
}

// unifyDir converts saved files in dr whose type differs from targetFormat (or
// the folder's most common type when targetFormat is empty). Conversion
// happens after downloading so files can still be written in order as they
// arrive, and runs on every CPU core.
func (j *Job) unifyDir(ctx context.Context, dr *dirRun, targetFormat string, res *Result) {
	if j.Convert == nil || len(dr.saved) == 0 {
		return
	}
	target := targetFormat
	if target == "" {
		target = commonExt(dr.saved)
	}
	var todo []int
	for i, name := range dr.saved {
		if fileExt(name) != target {
			todo = append(todo, i)
		}
	}
	if len(todo) == 0 {
		return
	}

	type converted struct {
		index   int
		renamed string
		err     error
	}
	// Workers read their own copy of the names; dr and res are only written below.
	names := slices.Clone(dr.saved)
	jobs := make(chan int)
	results := make(chan converted)
	var wg sync.WaitGroup
	for range min(runtime.NumCPU(), len(todo)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				name := names[i]
				renamed := strings.TrimSuffix(name, fileExt(name)) + target
				results <- converted{i, renamed, j.convertFile(ctx, dr.dir, name, renamed, target)}
			}
		}()
	}
	go func() {
	feed:
		for _, i := range todo {
			select {
			case jobs <- i:
			case <-ctx.Done():
				break feed
			}
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()

	// Apply results here, not in the workers, so events and the result are
	// only touched from one goroutine.
	var failed []converted
	done := 0
	for c := range results {
		done++
		if c.err != nil {
			if !errors.Is(c.err, context.Canceled) {
				failed = append(failed, c)
			}
			continue
		}
		previous := dr.saved[c.index]
		dr.saved[c.index] = c.renamed
		res.Saved[dr.savedIdx[c.index]] = c.renamed
		j.emit(Event{Kind: Converted, Done: done, Total: len(todo), Dir: dr.dir, File: c.renamed, Previous: previous})
	}
	slices.SortFunc(failed, func(a, b converted) int { return a.index - b.index })
	for _, c := range failed {
		res.NotConverted = append(res.NotConverted, Problem{dr.saved[c.index], c.err.Error()})
	}
}

func (j *Job) convertFile(ctx context.Context, dir, from, to, ext string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, from))
	if err != nil {
		return err
	}
	out, err := j.Convert(ctx, data, ext)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := writeFile(dir, to, out); err != nil {
		return err
	}
	return os.Remove(filepath.Join(dir, from))
}

// commonExt returns the most frequent extension among names; on a tie the
// one that reached the top count first wins.
func commonExt(names []string) string {
	counts := make(map[string]int)
	best := ""
	for _, name := range names {
		ext := fileExt(name)
		counts[ext]++
		if counts[ext] > counts[best] {
			best = ext
		}
	}
	return best
}

func fileExt(name string) string {
	return strings.TrimPrefix(filepath.Ext(name), ".")
}

// download fetches items with at most workers in flight and closes out when
// all started downloads have reported. Each item also takes a place in window,
// which the caller frees once the item is saved.
func (j *Job) download(ctx context.Context, items []item, workers int, window chan<- struct{}, out chan<- outcome) {
	defer close(out)
	var wg sync.WaitGroup
	defer wg.Wait()
	slots := make(chan struct{}, workers)
	for i, it := range items {
		select {
		case window <- struct{}{}:
		case <-ctx.Done():
			return
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			img, err := j.Fetch(ctx, it.url, it.referer)
			out <- outcome{index: i, img: img, err: err}
		}()
	}
}

// check validates a downloaded image against the filters. It returns the file
// extension, a skip reason (empty to keep it), and whether the pixel size was
// needed but could not be read.
func check(img fetch.Image, rawURL string, opts Options, types []string) (ext, skip string, unmeasured bool) {
	contentType := img.ContentType
	if !naming.IsImage(contentType) {
		// Some hosts label images application/octet-stream.
		if sniffed := http.DetectContentType(img.Data); naming.IsImage(sniffed) {
			contentType = sniffed
		} else {
			return "", fmt.Sprintf("not an image (%s)", orUnknown(img.ContentType)), false
		}
	}
	ext = firstNonEmpty(naming.ExtFromContentType(contentType), naming.ExtFromURL(img.FinalURL), naming.ExtFromURL(rawURL), "img")

	if len(types) > 0 && !slices.Contains(types, ext) {
		return ext, fmt.Sprintf("type %s not selected", ext), false
	}
	if opts.MinBytes > 0 && int64(len(img.Data)) < opts.MinBytes {
		return ext, fmt.Sprintf("%d bytes is below the minimum size", len(img.Data)), false
	}
	if opts.MinWidth > 0 || opts.MinHeight > 0 {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(img.Data))
		if err != nil {
			return ext, "", true
		}
		if cfg.Width < opts.MinWidth || cfg.Height < opts.MinHeight {
			return ext, fmt.Sprintf("%dx%d px is below the minimum size", cfg.Width, cfg.Height), false
		}
	}
	return ext, "", false
}

// writeFile writes through a temporary name so a half-written file never
// shows up under its final name.
func writeFile(dir, name string, data []byte) error {
	final := filepath.Join(dir, name)
	tmp := final + ".part"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func normalizeTypes(types []string) []string {
	aliases := map[string]string{"jpeg": "jpg", "jpe": "jpg", "tiff": "tif"}
	out := make([]string, 0, len(types))
	for _, t := range types {
		t = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(t), "."))
		if alias, ok := aliases[t]; ok {
			t = alias
		}
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

func (j *Job) emit(ev Event) {
	if j.OnEvent != nil {
		j.OnEvent(ev)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func orUnknown(contentType string) string {
	if contentType == "" {
		return "no content type"
	}
	return contentType
}
