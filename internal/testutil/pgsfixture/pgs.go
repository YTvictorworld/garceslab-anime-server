// Package pgsfixture writes small PGS (Blu-ray "Presentation Graphic Stream", .sup) subtitle
// files for the generated test videos (scripts/fixtures/make-transcode-fixtures.sh). ffmpeg can
// copy PGS into a Matroska file but can't encode it, so the fixtures' image subtitles are made
// here, from known sentences drawn with the Go font: the later subtitle recognition (OCR) can be
// checked against text we know, and nothing copyrighted is used.
//
// Only the parts a player needs are written: one display set per subtitle (presentation
// composition, window definition, palette, objects, end) and an empty display set that clears it.
package pgsfixture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"time"
)

// Segment types of a PGS stream.
const (
	segmentPalette      = 0x14
	segmentObject       = 0x15
	segmentPresentation = 0x16
	segmentWindow       = 0x17
	segmentEnd          = 0x80
)

// maxObjectFragment is the largest object data one ODS segment carries: a segment's size field
// is 16 bits, and the first fragment also holds the 7-byte object header and 4-byte size/width/
// height block.
const maxObjectFragment = 0xFFFF - 11

// Color is a palette entry in the YCbCr colour space PGS uses, with its opacity.
type Color struct {
	Y, Cr, Cb, Alpha uint8
}

// Some palette colours (BT.709, limited range, as Blu-ray authoring tools write them).
var (
	Transparent = Color{Y: 16, Cr: 128, Cb: 128, Alpha: 0}
	White       = Color{Y: 235, Cr: 128, Cb: 128, Alpha: 255}
	Black       = Color{Y: 16, Cr: 128, Cb: 128, Alpha: 255}
	Yellow      = Color{Y: 219, Cr: 138, Cb: 16, Alpha: 255}
	Red         = Color{Y: 63, Cr: 240, Cb: 102, Alpha: 255}
)

// Object is one bitmap on screen: its palette indexes and where it goes.
type Object struct {
	X, Y   int
	Bitmap *image.Paletted
}

// DisplaySet is one subtitle: the objects shown from Start until End, with one palette.
type DisplaySet struct {
	Start, End time.Duration
	Palette    []Color
	Objects    []Object
}

// Write writes the display sets as a .sup stream for a video of the given size. Each set is
// followed by an empty one at its End that clears the screen.
func Write(w io.Writer, width, height int, sets []DisplaySet) error {
	var buf bytes.Buffer
	composition := uint16(0)
	for i, set := range sets {
		if len(set.Objects) == 0 || len(set.Objects) > 2 {
			return fmt.Errorf("display set %d: PGS shows one or two objects, got %d", i, len(set.Objects))
		}
		if len(set.Palette) == 0 || len(set.Palette) > 255 {
			return fmt.Errorf("display set %d: palette needs 1 to 255 colours", i)
		}
		if set.End <= set.Start {
			return fmt.Errorf("display set %d: ends before it starts", i)
		}
		pts := toPTS(set.Start)

		// Presentation composition: an epoch start showing every object in its own window.
		pcs := new(bytes.Buffer)
		writeU16(pcs, width)
		writeU16(pcs, height)
		pcs.WriteByte(0x10) // frame rate (unused by players)
		writeU16(pcs, int(composition))
		pcs.WriteByte(0x80) // composition state: epoch start
		pcs.WriteByte(0x00) // palette update flag
		pcs.WriteByte(0x00) // palette id
		pcs.WriteByte(byte(len(set.Objects)))
		for id, obj := range set.Objects {
			writeU16(pcs, id) // object id
			pcs.WriteByte(byte(id))
			pcs.WriteByte(0x00) // not cropped
			writeU16(pcs, obj.X)
			writeU16(pcs, obj.Y)
		}
		if err := writeSegment(&buf, pts, segmentPresentation, pcs.Bytes()); err != nil {
			return err
		}

		// Window definition: one window per object, the object's size.
		wds := new(bytes.Buffer)
		wds.WriteByte(byte(len(set.Objects)))
		for id, obj := range set.Objects {
			b := obj.Bitmap.Bounds()
			if obj.X+b.Dx() > width || obj.Y+b.Dy() > height {
				return fmt.Errorf("display set %d: object %d is outside the %dx%d video", i, id, width, height)
			}
			wds.WriteByte(byte(id))
			writeU16(wds, obj.X)
			writeU16(wds, obj.Y)
			writeU16(wds, b.Dx())
			writeU16(wds, b.Dy())
		}
		if err := writeSegment(&buf, pts, segmentWindow, wds.Bytes()); err != nil {
			return err
		}

		// Palette definition.
		pds := new(bytes.Buffer)
		pds.WriteByte(0x00) // palette id
		pds.WriteByte(0x00) // palette version
		for idx, c := range set.Palette {
			pds.Write([]byte{byte(idx), c.Y, c.Cr, c.Cb, c.Alpha})
		}
		if err := writeSegment(&buf, pts, segmentPalette, pds.Bytes()); err != nil {
			return err
		}

		// Object definitions, split over several segments when the bitmap is large.
		for id, obj := range set.Objects {
			if err := writeObject(&buf, pts, id, obj.Bitmap, len(set.Palette)); err != nil {
				return fmt.Errorf("display set %d: %w", i, err)
			}
		}
		if err := writeSegment(&buf, pts, segmentEnd, nil); err != nil {
			return err
		}
		composition++

		// The empty display set that clears the screen at End.
		endPTS := toPTS(set.End)
		clear := new(bytes.Buffer)
		writeU16(clear, width)
		writeU16(clear, height)
		clear.WriteByte(0x10)
		writeU16(clear, int(composition))
		clear.WriteByte(0x00) // normal
		clear.WriteByte(0x00)
		clear.WriteByte(0x00)
		clear.WriteByte(0x00) // no objects
		if err := writeSegment(&buf, endPTS, segmentPresentation, clear.Bytes()); err != nil {
			return err
		}
		if err := writeSegment(&buf, endPTS, segmentWindow, wds.Bytes()); err != nil {
			return err
		}
		if err := writeSegment(&buf, endPTS, segmentEnd, nil); err != nil {
			return err
		}
		composition++
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func writeObject(buf *bytes.Buffer, pts uint32, id int, bitmap *image.Paletted, paletteSize int) error {
	b := bitmap.Bounds()
	if b.Dx() < 8 || b.Dy() < 8 || b.Dx() > 4096 || b.Dy() > 4096 {
		return fmt.Errorf("object %d: size %dx%d outside PGS's 8..4096", id, b.Dx(), b.Dy())
	}
	data, err := EncodeRLE(bitmap, paletteSize)
	if err != nil {
		return fmt.Errorf("object %d: %w", id, err)
	}
	// The object data length counts the width and height (4 bytes) and the RLE data.
	total := len(data) + 4
	if total > 0xFFFFFF {
		return fmt.Errorf("object %d: bitmap too large", id)
	}
	for offset, first := 0, true; first || offset < len(data); first = false {
		seg := new(bytes.Buffer)
		writeU16(seg, id)
		seg.WriteByte(0x00) // object version
		chunk := maxObjectFragment
		if !first {
			chunk += 7 // later fragments carry no size/width/height block
		}
		end := min(offset+chunk, len(data))
		flags := byte(0)
		if first {
			flags |= 0x80
		}
		if end == len(data) {
			flags |= 0x40
		}
		seg.WriteByte(flags)
		if first {
			seg.Write([]byte{byte(total >> 16), byte(total >> 8), byte(total)})
			writeU16(seg, b.Dx())
			writeU16(seg, b.Dy())
		}
		seg.Write(data[offset:end])
		offset = end
		if err := writeSegment(buf, pts, segmentObject, seg.Bytes()); err != nil {
			return err
		}
	}
	return nil
}

// EncodeRLE encodes a bitmap with PGS's run-length coding: each line is a list of runs of one
// palette index, ended by 00 00.
func EncodeRLE(bitmap *image.Paletted, paletteSize int) ([]byte, error) {
	b := bitmap.Bounds()
	var out bytes.Buffer
	for y := b.Min.Y; y < b.Max.Y; y++ {
		x := b.Min.X
		for x < b.Max.X {
			c := bitmap.ColorIndexAt(x, y)
			if int(c) >= paletteSize {
				return nil, fmt.Errorf("pixel (%d,%d) uses colour %d outside the %d-colour palette", x, y, c, paletteSize)
			}
			run := 1
			for x+run < b.Max.X && bitmap.ColorIndexAt(x+run, y) == c && run < 16383 {
				run++
			}
			writeRun(&out, c, run)
			x += run
		}
		out.Write([]byte{0x00, 0x00})
	}
	return out.Bytes(), nil
}

func writeRun(out *bytes.Buffer, c uint8, run int) {
	switch {
	case c != 0 && run <= 2:
		for range run {
			out.WriteByte(c)
		}
	case c == 0 && run < 64:
		out.Write([]byte{0x00, byte(run)})
	case c == 0:
		out.Write([]byte{0x00, 0x40 | byte(run>>8), byte(run)})
	case run < 64:
		out.Write([]byte{0x00, 0x80 | byte(run), c})
	default:
		out.Write([]byte{0x00, 0xC0 | byte(run>>8), byte(run), c})
	}
}

// DecodeRLE decodes PGS run-length data into palette indexes (for the tests).
func DecodeRLE(data []byte, width, height int) (*image.Paletted, error) {
	img := image.NewPaletted(image.Rect(0, 0, width, height), nil)
	x, y := 0, 0
	put := func(c uint8, n int) error {
		if y >= height || x+n > width {
			return errors.New("run outside the bitmap")
		}
		for range n {
			img.SetColorIndex(x, y, c)
			x++
		}
		return nil
	}
	for i := 0; i < len(data); {
		b := data[i]
		i++
		if b != 0 {
			if err := put(b, 1); err != nil {
				return nil, err
			}
			continue
		}
		if i >= len(data) {
			return nil, errors.New("truncated run")
		}
		flag := data[i]
		i++
		if flag == 0 {
			x, y = 0, y+1
			continue
		}
		n := int(flag & 0x3F)
		if flag&0x40 != 0 {
			if i >= len(data) {
				return nil, errors.New("truncated run length")
			}
			n = n<<8 | int(data[i])
			i++
		}
		c := uint8(0)
		if flag&0x80 != 0 {
			if i >= len(data) {
				return nil, errors.New("truncated run colour")
			}
			c = data[i]
			i++
		}
		if err := put(c, n); err != nil {
			return nil, err
		}
	}
	if y != height {
		return nil, fmt.Errorf("decoded %d lines, want %d", y, height)
	}
	return img, nil
}

func writeSegment(w *bytes.Buffer, pts uint32, kind byte, payload []byte) error {
	if len(payload) > 0xFFFF {
		return fmt.Errorf("segment 0x%02x too large (%d bytes)", kind, len(payload))
	}
	w.WriteString("PG")
	_ = binary.Write(w, binary.BigEndian, pts)
	_ = binary.Write(w, binary.BigEndian, uint32(0)) // DTS: players ignore it
	w.WriteByte(kind)
	_ = binary.Write(w, binary.BigEndian, uint16(len(payload)))
	w.Write(payload)
	return nil
}

func writeU16(w *bytes.Buffer, v int) {
	w.WriteByte(byte(v >> 8))
	w.WriteByte(byte(v))
}

// toPTS converts a time to PGS's 90 kHz clock.
func toPTS(d time.Duration) uint32 {
	return uint32(d.Microseconds() * 90 / 1000)
}
