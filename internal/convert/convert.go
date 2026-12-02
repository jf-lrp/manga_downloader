// Package convert re-encodes images between the formats Go can read and
// write without cgo. It also registers the image decoders the app uses.
package convert

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

// JPEGQuality is high enough that re-encoded pages show no visible loss.
const JPEGQuality = 95

// MaxPixels bounds the images decoded in full. A small file can claim huge
// dimensions, and decoding it would allocate gigabytes; real manga pages are
// a few megapixels.
const MaxPixels = 100_000_000

var (
	// ErrUnsupported means the source or target format needs another
	// converter, such as the browser.
	ErrUnsupported = errors.New("conversion not supported")
	// ErrTooLarge means the image's dimensions exceed MaxPixels.
	ErrTooLarge = errors.New("image too large")
)

// CheckSize reads only the image header and reports ErrTooLarge if decoding
// it would exceed MaxPixels. Formats Go cannot read return ErrUnsupported.
func CheckSize(data []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if errors.Is(err, image.ErrFormat) {
		return fmt.Errorf("%w: cannot read this image format", ErrUnsupported)
	}
	if err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return fmt.Errorf("%w: %dx%d px", ErrTooLarge, cfg.Width, cfg.Height)
	}
	return nil
}

// To re-encodes data as ext: "jpg", "png" or "gif". Transparent areas become
// white in JPG output.
func To(data []byte, ext string) ([]byte, error) {
	if err := CheckSize(data); err != nil {
		return nil, err
	}
	switch ext {
	case "jpg", "png", "gif":
	default:
		return nil, fmt.Errorf("%w: cannot write %s", ErrUnsupported, ext)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	var buf bytes.Buffer
	switch ext {
	case "jpg":
		err = jpeg.Encode(&buf, onWhite(img), &jpeg.Options{Quality: JPEGQuality})
	case "png":
		err = png.Encode(&buf, img)
	case "gif":
		err = gif.Encode(&buf, img, nil)
	}
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", ext, err)
	}
	return buf.Bytes(), nil
}

func onWhite(img image.Image) image.Image {
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Over)
	return out
}
