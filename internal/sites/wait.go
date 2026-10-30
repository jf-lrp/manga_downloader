package sites

import (
	"fmt"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/browser"
)

// WaitFor waits until an element matching selector exists, for readers that
// build their pages after the page has loaded.
func WaitFor(p *browser.Page, selector string, timeout time.Duration) error {
	js := fmt.Sprintf(`(async () => {
		const deadline = Date.now() + %d
		while (Date.now() < deadline) {
			if (document.querySelector(%q)) return true
			await new Promise((r) => setTimeout(r, 200))
		}
		return false
	})()`, timeout.Milliseconds(), selector)
	found, err := browser.Eval[bool](p, js)
	if err != nil {
		return fmt.Errorf("wait for the reader: %w", err)
	}
	if !found {
		return fmt.Errorf("the reader did not appear within %s (no %q on the page)", timeout, selector)
	}
	return nil
}

// EverySlotHasImage checks that each page slot of a reader ended up with a
// loaded image, so a page that failed to load is reported instead of being
// silently left out of the numbering.
func EverySlotHasImage(p *browser.Page, slotSelector string) error {
	js := fmt.Sprintf(`(() => {
		const slots = [...document.querySelectorAll(%q)]
		const loaded = slots.filter((s) => [...s.querySelectorAll('img')].some((i) => i.complete && i.naturalWidth > 0))
		return [loaded.length, slots.length]
	})()`, slotSelector)
	counts, err := browser.Eval[[]int](p, js)
	if err != nil {
		return fmt.Errorf("count pages: %w", err)
	}
	if len(counts) != 2 || counts[1] == 0 {
		return fmt.Errorf("found no pages in the reader")
	}
	if counts[0] < counts[1] {
		return fmt.Errorf("only %d of %d pages loaded", counts[0], counts[1])
	}
	return nil
}
