package sites

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/browser"
)

// Mangafire handles mangafire.* chapters and volumes. The reader is a paged
// Swiper carousel, often with two pages per slide. A slide only gets its
// images when it comes near the current one, and slides far behind lose
// theirs again, so the adapter steps through every slide and records each
// page as it appears.
type Mangafire struct{}

const (
	mangafireSlide = ".reader-swiper__slide"
	// mangafireTimeout covers stepping through a whole volume.
	mangafireTimeout = 5 * time.Minute
	// mangafireSlideWait bounds the wait for one slide's images, so one page
	// that never loads does not stall the rest.
	mangafireSlideWait = 20 * time.Second
)

func init() { registered = append(registered, Mangafire{}) }

func (Mangafire) Name() string           { return "mangafire" }
func (Mangafire) Match(host string) bool { return hasLabel(host, "mangafire") }
func (Mangafire) NeedsBrowser() bool     { return true }
func (Mangafire) Container() string      { return mangafireSlide }

// mangafirePages is what the stepping script reports: each page's image URL
// and its page number from the image's alt text ("page 12"), or 0 if absent.
type mangafirePages struct {
	URLs     []string `json:"urls"`
	Numbers  []int    `json:"numbers"`
	TimedOut bool     `json:"timedOut"`
}

func (Mangafire) LoadAll(ctx context.Context, p *browser.Page) ([]string, error) {
	if err := WaitFor(p, mangafireSlide+" img", 45*time.Second); err != nil {
		return nil, err
	}
	js := fmt.Sprintf(`(async () => {
		const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
		const carousel = document.querySelector('.swiper')
		const swiper = carousel && carousel.swiper
		if (!swiper) throw new Error('the paged reader was not found')
		const slides = [...carousel.querySelectorAll(%q)]
		const deadline = Date.now() + %d
		const seen = new Map()
		for (let i = 0; i < slides.length && Date.now() < deadline; i++) {
			swiper.slideTo(i, 0)
			const slideDeadline = Math.min(deadline, Date.now() + %d)
			let imgs = []
			while (Date.now() < slideDeadline) {
				imgs = [...slides[i].querySelectorAll('img')]
				if (slides[i].querySelector('.reader__end')) break
				if (imgs.length && imgs.every((im) => im.complete && im.naturalWidth > 0)) break
				await sleep(100)
			}
			for (const im of imgs) {
				const url = im.currentSrc || im.src
				const m = /\d+/.exec(im.alt || '')
				if (url && !seen.has(url)) seen.set(url, m ? Number(m[0]) : 0)
			}
		}
		swiper.slideTo(0, 0)
		const pages = [...seen]
		if (pages.every(([, n]) => n > 0)) pages.sort((a, b) => a[1] - b[1])
		return { urls: pages.map(([u]) => u), numbers: pages.map(([, n]) => n), timedOut: Date.now() >= deadline }
	})()`, mangafireSlide, mangafireTimeout.Milliseconds(), mangafireSlideWait.Milliseconds())

	pages, err := browser.Eval[mangafirePages](p, js)
	if err != nil {
		return nil, fmt.Errorf("step through the reader: %w", err)
	}
	if pages.TimedOut {
		return nil, fmt.Errorf("the reader was still loading after %s", mangafireTimeout)
	}
	if len(pages.URLs) == 0 {
		return nil, fmt.Errorf("found no pages in the reader")
	}
	if missing := missingPages(pages.Numbers); len(missing) > 0 {
		return nil, fmt.Errorf("pages %s did not load", strings.Join(missing, ", "))
	}
	return pages.URLs, nil
}

// missingPages lists the numbers absent from a sorted run that should be
// 1, 2, ... n. Unnumbered pages (0) are not checked.
func missingPages(numbers []int) []string {
	have := make(map[int]bool, len(numbers))
	highest := 0
	for _, n := range numbers {
		if n <= 0 {
			return nil
		}
		have[n] = true
		highest = max(highest, n)
	}
	var missing []string
	for n := 1; n <= highest; n++ {
		if !have[n] {
			missing = append(missing, fmt.Sprint(n))
		}
	}
	return missing
}
