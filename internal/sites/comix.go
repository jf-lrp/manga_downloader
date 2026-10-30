package sites

import (
	"context"
	"time"

	"github.com/jf-lrp/manga_downloader/internal/browser"
)

// Comix handles comix.* chapters. The reader is a script-built long strip
// that scrolls inside its own element and only adds a page's <img> once the
// page comes near the view; loaded pages stay in the DOM.
type Comix struct{}

const (
	comixScroller = ".rpage-main"
	// comixSlot holds one page. Comments also sit inside the reader, so
	// extraction is limited to the slots.
	comixSlot = ".rpage-page"
)

func init() { registered = append(registered, Comix{}) }

func (Comix) Name() string           { return "comix" }
func (Comix) Match(host string) bool { return hasLabel(host, "comix") }
func (Comix) NeedsBrowser() bool     { return true }
func (Comix) Container() string      { return comixSlot }

func (Comix) LoadAll(ctx context.Context, p *browser.Page) ([]string, error) {
	if err := WaitFor(p, comixSlot+" img", 45*time.Second); err != nil {
		return nil, err
	}
	if err := ScrollToEnd(p, comixScroller, scrollTimeout); err != nil {
		return nil, err
	}
	return nil, EverySlotHasImage(p, comixSlot)
}
