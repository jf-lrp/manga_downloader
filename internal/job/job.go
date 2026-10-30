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

	"github.com/jf-lrp/manga_downloader/internal/convert"
	"github.com/jf-lrp/manga_downloader/internal/extract"
	"github.com/jf-lrp/manga_downloader/internal/fetch"
	"github.com/jf-lrp/manga_downloader/internal/naming"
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
	Found   int       `json:"found"`
	Saved   []string  `json:"saved"`
	Skipped []Problem `json:"skipped"`
	Failed  []Problem `json:"failed"`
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
	Fetch    Fetcher
	// Convert unifies a run's file types. Nil leaves files as downloaded.
	Convert Converter
	OnEvent func(Event)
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

	var res Result
	next, err := naming.NextIndexInDir(opts.OutputDir)
	if err != nil {
		return res, fmt.Errorf("read output folder: %w", err)
	}
	// The run's total is not known until every link is read, so numbers start
	// at the narrowest width and widen at the end if the run needs it.
	width := naming.PadWidth(next)
	seen := make(map[string]bool)
	for i, page := range pages {
		if ctx.Err() != nil {
			break
		}
		j.emit(Event{Kind: Discovering, Link: i + 1, Links: len(pages), Done: i, Total: len(pages), URL: page})
		urls, err := j.Discover(ctx, page)
		if errors.Is(err, context.Canceled) {
			break
		}
		if err != nil {
			res.Failed = append(res.Failed, Problem{page, "page: " + err.Error()})
			continue
		}
		var items []item
		for _, u := range urls {
			if !seen[u] {
				seen[u] = true
				items = append(items, item{url: u, referer: page})
			}
		}
		res.Found += len(items)
		if len(items) == 0 {
			continue
		}
		if err := os.MkdirAll(opts.OutputDir, 0o755); err != nil {
			return res, fmt.Errorf("create output folder: %w", err)
		}
		next = j.save(ctx, i+1, len(pages), items, next, width, opts, types, &res)
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	j.widen(opts.OutputDir, width, &res)
	j.unify(ctx, opts.OutputDir, &res)
	return res, nil
}

// save downloads the items of link (1-based, of links) and writes the kept
// ones numbered from next, in page order. It returns the next free number.
func (j *Job) save(ctx context.Context, link, links int, items []item, next, width int, opts Options, types []string, res *Result) int {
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
			ev := Event{Link: link, Links: links, Done: done, Total: len(items), URL: items[o.index].url}
			ext, skip, unmeasured := check(o.img, ev.URL, opts, types)
			switch {
			case o.err != nil:
				ev.Kind, ev.Reason = Failed, o.err.Error()
			case skip != "":
				ev.Kind, ev.Reason = Skipped, skip
			default:
				name := naming.BuildName(next, width, ext)
				if err := writeFile(opts.OutputDir, name, o.img.Data); err != nil {
					ev.Kind, ev.Reason = Failed, "save: "+err.Error()
					break
				}
				next++
				ev.Kind, ev.File = Saved, name
				res.Saved = append(res.Saved, name)
				if unmeasured {
					res.Unmeasured++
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
	return next
}

// widen renames the run's files to a wider number if the run went past what
// its starting width holds, such as 999.jpg followed by 1000.jpg, so they
// still sort in order.
func (j *Job) widen(dir string, width int, res *Result) {
	if len(res.Saved) == 0 {
		return
	}
	last, _ := naming.Index(res.Saved[len(res.Saved)-1])
	wide := naming.PadWidth(last)
	if wide == width {
		return
	}
	for i, name := range res.Saved {
		n, _ := naming.Index(name)
		renamed := naming.BuildName(n, wide, fileExt(name))
		if err := os.Rename(filepath.Join(dir, name), filepath.Join(dir, renamed)); err != nil {
			continue
		}
		res.Saved[i] = renamed
		j.emit(Event{Kind: Converted, Done: i + 1, Total: len(res.Saved), File: renamed, Previous: name})
	}
}

// unify converts saved files whose type differs from the run's most common
// type, so one run ends up with a single file type. Conversion happens after
// downloading so files can still be written in order as they arrive, and
// runs on every CPU core.
func (j *Job) unify(ctx context.Context, dir string, res *Result) {
	if j.Convert == nil {
		return
	}
	target := commonExt(res.Saved)
	var todo []int
	for i, name := range res.Saved {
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
	// Workers read their own copy of the names; res is only written below.
	names := slices.Clone(res.Saved)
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
				results <- converted{i, renamed, j.convertFile(ctx, dir, name, renamed, target)}
			}
		}()
	}
	go func() {
		for _, i := range todo {
			jobs <- i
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
			failed = append(failed, c)
			continue
		}
		previous := res.Saved[c.index]
		res.Saved[c.index] = c.renamed
		j.emit(Event{Kind: Converted, Done: done, Total: len(todo), File: c.renamed, Previous: previous})
	}
	slices.SortFunc(failed, func(a, b converted) int { return a.index - b.index })
	for _, c := range failed {
		res.NotConverted = append(res.NotConverted, Problem{res.Saved[c.index], c.err.Error()})
	}
}

func (j *Job) convertFile(ctx context.Context, dir, from, to, ext string) error {
	data, err := os.ReadFile(filepath.Join(dir, from))
	if err != nil {
		return err
	}
	out, err := j.Convert(ctx, data, ext)
	if err != nil {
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
