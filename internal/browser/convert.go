package browser

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/chromedp/chromedp"

	"github.com/jf-lrp/manga_downloader/internal/convert"
)

// convertQuality matches the JPEG quality of the Go converter; WebP uses a
// slightly lower quality so "convert to WebP" meaningfully saves space.
const (
	jpegConvertQuality = 0.95
	webpConvertQuality = 0.85
)

var canvasTypes = map[string]struct {
	mime    string
	quality float64
}{
	"jpg":  {"image/jpeg", jpegConvertQuality},
	"png":  {"image/png", 1},
	"webp": {"image/webp", webpConvertQuality},
}

type convertTab struct {
	ctx    context.Context
	cancel context.CancelFunc
}

func (b *Browser) acquireConvertTab(ctx context.Context) (*convertTab, error) {
	select {
	case b.convSem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	b.convMu.Lock()
	var tab *convertTab
	if n := len(b.convTabs); n > 0 {
		tab = b.convTabs[n-1]
		b.convTabs = b.convTabs[:n-1]
	}
	b.convMu.Unlock()
	if tab != nil && tab.ctx.Err() == nil {
		return tab, nil
	}
	if tab != nil {
		tab.cancel()
	}
	tabCtx, cancel := chromedp.NewContext(b.ctx)
	return &convertTab{ctx: tabCtx, cancel: cancel}, nil
}

func (b *Browser) releaseConvertTab(tab *convertTab, reuse bool) {
	if reuse && b.ctx.Err() == nil && tab.ctx.Err() == nil {
		b.convMu.Lock()
		b.convTabs = append(b.convTabs, tab)
		b.convMu.Unlock()
	} else {
		tab.cancel()
	}
	<-b.convSem
}

// Convert re-encodes an image the browser can decode, including AVIF, as
// "jpg", "png" or "webp" by drawing it on a canvas in a blank tab.
// Transparent areas become white in JPG output.
func (b *Browser) Convert(ctx context.Context, data []byte, ext string) ([]byte, error) {
	spec, ok := canvasTypes[ext]
	if !ok {
		return nil, fmt.Errorf("the browser cannot write %s", ext)
	}
	tab, err := b.acquireConvertTab(ctx)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, tab.cancel)

	js := fmt.Sprintf(`(async () => {
		const bytes = Uint8Array.from(atob(%q), (c) => c.charCodeAt(0))
		const bitmap = await createImageBitmap(new Blob([bytes]))
		try {
			if (bitmap.width * bitmap.height > %[4]d) throw new Error('image too large')
			const canvas = new OffscreenCanvas(bitmap.width, bitmap.height)
			const g = canvas.getContext('2d')
			if (%[2]q === 'image/jpeg') {
				g.fillStyle = '#fff'
				g.fillRect(0, 0, canvas.width, canvas.height)
			}
			g.drawImage(bitmap, 0, 0)
			const blob = await canvas.convertToBlob({ type: %[2]q, quality: %[3]v })
			if (blob.type !== %[2]q) throw new Error('cannot encode ' + %[2]q)
			const out = new Uint8Array(await blob.arrayBuffer())
			let s = ''
			for (let i = 0; i < out.length; i += 0x8000) s += String.fromCharCode(...out.subarray(i, i + 0x8000))
			return btoa(s)
		} finally {
			bitmap.close()
		}
	})()`, base64.StdEncoding.EncodeToString(data), spec.mime, spec.quality, convert.MaxPixels)

	encoded, err := chromedp.Run(tab.ctx, chromedp.Evaluate[string](js, chromedp.EvalAwaitPromise))
	notCancelled := stop()
	b.releaseConvertTab(tab, err == nil && notCancelled)
	if err != nil {
		return nil, fmt.Errorf("convert in the browser: %w", err)
	}
	return base64.StdEncoding.DecodeString(encoded)
}
