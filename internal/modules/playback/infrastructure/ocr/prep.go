package ocr

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"image"
	"image/color"
	"image/png"

	"seanime/internal/modules/playback/domain"
)

// Bitmap preparation (plan §5.3 step 4): crop to the text, flatten on alpha and luma to black text
// on white, upscale ×2, threshold. The decoder's bitmaps are untrusted input: their size is capped
// before anything is allocated, so Tesseract only ever gets bounded PNGs.

const (
	// maxInputPixels caps the decoded bitmap (1920×1080, the decoder's own object cap).
	maxInputPixels = 1920 * 1080
	// scale is the upscale factor (Tesseract reads small subtitle text better at twice the size).
	scale = 2
	// margin is the white border around the text, in output pixels.
	margin = 16
	// inkAlpha is how opaque a pixel must be to count; minContrast the brightness difference
	// that tells text from its outline.
	inkAlpha    = 128
	minContrast = 40
)

// ErrImageTooLarge is returned for a bitmap over the size cap.
var ErrImageTooLarge = errors.New("ocr: subtitle image too large")

// Prepared is a bitmap ready for Tesseract.
type Prepared struct {
	PNG []byte
	// Hash identifies the prepared image: identical bitmaps are recognised once.
	Hash [32]byte
	// UnusualColour: the text's main colour isn't white/grey or yellow (a sign).
	UnusualColour bool
	// Empty: no text pixel at all.
	Empty bool
}

// Prepare makes the black-on-white, ×2 PNG of a subtitle bitmap.
func Prepare(img image.Image) (Prepared, error) {
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return Prepared{Empty: true}, nil
	}
	if b.Dx()*b.Dy() > maxInputPixels || b.Dx() > 4096 || b.Dy() > 4096 {
		return Prepared{}, ErrImageTooLarge
	}
	// Text and outline are told apart by brightness relative to each other: the threshold is
	// midway between the darkest and the brightest opaque pixels (white or yellow text on a dark
	// outline, but also red or blue text on black), or every opaque pixel when the bitmap has a
	// single shade.
	px := func(c color.Color) (bool, uint8, uint8, uint8, int) {
		r, g, bl, a := c.RGBA()
		if a>>8 < inkAlpha {
			return false, 0, 0, 0, 0
		}
		r8, g8, b8 := uint8(r*0xff/a), uint8(g*0xff/a), uint8(bl*0xff/a) // un-premultiplied
		return true, r8, g8, b8, (299*int(r8) + 587*int(g8) + 114*int(b8)) / 1000
	}
	lo, hi := 256, -1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if on, _, _, _, l := px(img.At(x, y)); on {
				lo, hi = min(lo, l), max(hi, l)
			}
		}
	}
	if hi < 0 {
		return Prepared{Empty: true}, nil
	}
	threshold := lo
	if hi-lo >= minContrast {
		threshold = (lo + hi + 1) / 2
	}
	ink := func(c color.Color) (bool, uint8, uint8, uint8) {
		on, r, g, bl, l := px(c)
		return on && l >= threshold, r, g, bl
	}
	// The text's bounding box, and its main colour (the text pixels' mean).
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X-1, b.Min.Y-1
	var sumR, sumG, sumB, inks int
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			on, r, g, bl := ink(img.At(x, y))
			if !on {
				continue
			}
			minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x), max(maxY, y)
			sumR, sumG, sumB, inks = sumR+int(r), sumG+int(g), sumB+int(bl), inks+1
		}
	}
	if inks == 0 {
		return Prepared{Empty: true}, nil
	}
	w, h := maxX-minX+1, maxY-minY+1
	out := image.NewGray(image.Rect(0, 0, w*scale+2*margin, h*scale+2*margin))
	for i := range out.Pix {
		out.Pix[i] = 0xff
	}
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			if on, _, _, _ := ink(img.At(x, y)); !on {
				continue
			}
			ox, oy := margin+(x-minX)*scale, margin+(y-minY)*scale
			for dy := 0; dy < scale; dy++ {
				row := (oy + dy) * out.Stride
				for dx := 0; dx < scale; dx++ {
					out.Pix[row+ox+dx] = 0
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return Prepared{}, err
	}
	p := Prepared{PNG: buf.Bytes()}
	p.Hash = sha256.Sum256(out.Pix)
	p.UnusualColour = !domain.UsualSubtitleColour(uint8(sumR/inks), uint8(sumG/inks), uint8(sumB/inks))
	return p, nil
}
