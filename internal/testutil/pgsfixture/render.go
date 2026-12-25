package pgsfixture

import (
	"fmt"
	"image"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Palette indexes of a rendered bitmap: 0 transparent, 1 the text, 2 its outline.
const (
	IndexTransparent = 0
	IndexText        = 1
	IndexOutline     = 2
)

// RenderText draws one line of text with the Go font (BSD licence, shipped with
// golang.org/x/image) at the given size in pixels, with an outline of the given width, as palette
// indexes 0 (transparent), 1 (text) and 2 (outline). The text is thresholded, not anti-aliased:
// a PGS palette has few colours, and clean edges keep the later OCR check about the text.
func RenderText(text string, sizePx float64, outline int) (*image.Paletted, error) {
	parsed, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, fmt.Errorf("parse font: %w", err)
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: sizePx, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil, fmt.Errorf("font face: %w", err)
	}
	defer face.Close()

	metrics := face.Metrics()
	advance := font.MeasureString(face, text)
	pad := outline + 2
	width := advance.Ceil() + 2*pad
	height := (metrics.Ascent + metrics.Descent).Ceil() + 2*pad
	mask := image.NewAlpha(image.Rect(0, 0, width, height))
	d := &font.Drawer{
		Dst:  mask,
		Src:  image.Opaque,
		Face: face,
		Dot:  fixed.Point26_6{X: fixed.I(pad), Y: fixed.I(pad) + metrics.Ascent},
	}
	d.DrawString(text)

	out := image.NewPaletted(mask.Bounds(), nil)
	for y := range height {
		for x := range width {
			if mask.AlphaAt(x, y).A >= 128 {
				out.SetColorIndex(x, y, IndexText)
			}
		}
	}
	// The outline: every transparent pixel within `outline` pixels of the text.
	for y := range height {
		for x := range width {
			if out.ColorIndexAt(x, y) != IndexTransparent {
				continue
			}
			if nearText(out, x, y, outline) {
				out.SetColorIndex(x, y, IndexOutline)
			}
		}
	}
	return out, nil
}

func nearText(img *image.Paletted, x, y, r int) bool {
	b := img.Bounds()
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy > r*r {
				continue
			}
			px, py := x+dx, y+dy
			if px < b.Min.X || py < b.Min.Y || px >= b.Max.X || py >= b.Max.Y {
				continue
			}
			if img.ColorIndexAt(px, py) == IndexText {
				return true
			}
		}
	}
	return false
}

// Rotate turns a bitmap by the given angle in degrees (nearest neighbour, so the palette indexes
// stay as they are), growing it to fit: the "sign" fixture's slanted text.
func Rotate(src *image.Paletted, degrees float64) *image.Paletted {
	rad := degrees * math.Pi / 180
	sin, cos := math.Sin(rad), math.Cos(rad)
	sb := src.Bounds()
	w, h := float64(sb.Dx()), float64(sb.Dy())
	nw := int(math.Ceil(math.Abs(w*cos) + math.Abs(h*sin)))
	nh := int(math.Ceil(math.Abs(w*sin) + math.Abs(h*cos)))
	dst := image.NewPaletted(image.Rect(0, 0, nw, nh), nil)
	cx, cy := w/2, h/2
	ncx, ncy := float64(nw)/2, float64(nh)/2
	for y := range nh {
		for x := range nw {
			// Map back into the source.
			fx := float64(x) - ncx
			fy := float64(y) - ncy
			sx := fx*cos + fy*sin + cx
			sy := -fx*sin + fy*cos + cy
			ix, iy := int(math.Floor(sx)), int(math.Floor(sy))
			if ix < 0 || iy < 0 || ix >= sb.Dx() || iy >= sb.Dy() {
				continue
			}
			dst.SetColorIndex(x, y, src.ColorIndexAt(sb.Min.X+ix, sb.Min.Y+iy))
		}
	}
	return dst
}

// Crop trims the transparent border of a bitmap (PGS objects are at least 8×8).
func Crop(src *image.Paletted) *image.Paletted {
	b := src.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if src.ColorIndexAt(x, y) != IndexTransparent {
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x+1), max(maxY, y+1)
			}
		}
	}
	if maxX <= minX || maxY <= minY {
		return src
	}
	maxX = max(maxX, minX+8)
	maxY = max(maxY, minY+8)
	maxX, maxY = min(maxX, b.Max.X), min(maxY, b.Max.Y)
	dst := image.NewPaletted(image.Rect(0, 0, maxX-minX, maxY-minY), nil)
	for y := minY; y < maxY; y++ {
		for x := minX; x < maxX; x++ {
			dst.SetColorIndex(x-minX, y-minY, src.ColorIndexAt(x, y))
		}
	}
	return dst
}
