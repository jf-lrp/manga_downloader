package convert

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"testing"
)

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestToConvertsBetweenFormats(t *testing.T) {
	src := encodePNG(t, image.NewGray(image.Rect(0, 0, 40, 60)))
	tests := []struct {
		ext, wantType string
	}{
		{"jpg", "image/jpeg"},
		{"png", "image/png"},
		{"gif", "image/gif"},
	}
	for _, tt := range tests {
		out, err := To(src, tt.ext)
		if err != nil {
			t.Fatalf("To(%s): %v", tt.ext, err)
		}
		if got := http.DetectContentType(out); got != tt.wantType {
			t.Errorf("To(%s) produced %s", tt.ext, got)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
		if err != nil || cfg.Width != 40 || cfg.Height != 60 {
			t.Errorf("To(%s) size = %dx%d, %v", tt.ext, cfg.Width, cfg.Height, err)
		}
	}
}

func TestToJPGFillsTransparencyWithWhite(t *testing.T) {
	src := encodePNG(t, image.NewNRGBA(image.Rect(0, 0, 8, 8)))
	out, err := To(src, "jpg")
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(4, 4).RGBA()
	if r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
		t.Errorf("pixel = %v, want white", color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 255})
	}
}

func TestToUnsupported(t *testing.T) {
	src := encodePNG(t, image.NewGray(image.Rect(0, 0, 4, 4)))
	if _, err := To(src, "webp"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("webp target: err = %v, want ErrUnsupported", err)
	}
	avifLike := []byte("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00")
	if _, err := To(avifLike, "jpg"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("unreadable source: err = %v, want ErrUnsupported", err)
	}
}

// claimSize rewrites a PNG's header to claim w x h pixels, fixing the
// header's checksum so decoders accept it.
func claimSize(t *testing.T, w, h uint32) []byte {
	t.Helper()
	data := encodePNG(t, image.NewGray(image.Rect(0, 0, 1, 1)))
	// Signature (8) + length (4), then "IHDR" and its 13 data bytes.
	ihdr := data[12 : 12+4+13]
	binary.BigEndian.PutUint32(ihdr[4:], w)
	binary.BigEndian.PutUint32(ihdr[8:], h)
	binary.BigEndian.PutUint32(data[12+4+13:], crc32.ChecksumIEEE(ihdr))
	return data
}

func TestToRefusesHugeImages(t *testing.T) {
	data := claimSize(t, 60000, 60000)
	if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width != 60000 {
		t.Fatalf("crafted header not accepted: %+v, %v", cfg, err)
	}
	_, err := To(data, "jpg")
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if errors.Is(err, ErrUnsupported) {
		t.Error("a too-large image must not be handed to another converter")
	}
}
