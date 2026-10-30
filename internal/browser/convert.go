package browser

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/chromedp/chromedp"
)

// convertQuality matches the JPEG quality of the Go converter.
const convertQuality = 0.95

var canvasTypes = map[string]string{
	"jpg":  "image/jpeg",
	"png":  "image/png",
	"webp": "image/webp",
}

// Convert re-encodes an image the browser can decode, including AVIF, as
// "jpg", "png" or "webp" by drawing it on a canvas in a blank tab.
// Transparent areas become white in JPG output.
func (b *Browser) Convert(ctx context.Context, data []byte, ext string) ([]byte, error) {
	mimeType, ok := canvasTypes[ext]
	if !ok {
		return nil, fmt.Errorf("the browser cannot write %s", ext)
	}
	tabCtx, cancel := chromedp.NewContext(b.ctx)
	defer cancel()
	defer context.AfterFunc(ctx, cancel)()

	js := fmt.Sprintf(`(async () => {
		const bytes = Uint8Array.from(atob(%q), (c) => c.charCodeAt(0))
		const bitmap = await createImageBitmap(new Blob([bytes]))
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
	})()`, base64.StdEncoding.EncodeToString(data), mimeType, convertQuality)

	encoded, err := chromedp.Run(tabCtx, chromedp.Evaluate[string](js, chromedp.EvalAwaitPromise))
	if err != nil {
		return nil, fmt.Errorf("convert in the browser: %w", err)
	}
	return base64.StdEncoding.DecodeString(encoded)
}
