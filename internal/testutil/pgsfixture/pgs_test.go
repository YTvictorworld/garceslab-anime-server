package pgsfixture

import (
	"bytes"
	"encoding/binary"
	"image"
	"testing"

	"github.com/stretchr/testify/require"
)

// segment is one parsed PGS segment.
type segment struct {
	pts     uint32
	kind    byte
	payload []byte
}

func parseSegments(t *testing.T, data []byte) []segment {
	t.Helper()
	var out []segment
	for len(data) > 0 {
		require.GreaterOrEqual(t, len(data), 13, "truncated segment header")
		require.Equal(t, "PG", string(data[:2]))
		size := int(binary.BigEndian.Uint16(data[11:13]))
		require.GreaterOrEqual(t, len(data), 13+size, "truncated segment payload")
		out = append(out, segment{
			pts:     binary.BigEndian.Uint32(data[2:6]),
			kind:    data[10],
			payload: data[13 : 13+size],
		})
		data = data[13+size:]
	}
	return out
}

func TestRLERoundTrip(t *testing.T) {
	img := image.NewPaletted(image.Rect(0, 0, 300, 20), nil)
	for y := range 20 {
		for x := range 300 {
			switch {
			case x%97 == 0:
				img.SetColorIndex(x, y, 2) // single pixels
			case x > 100 && x < 290:
				img.SetColorIndex(x, y, 1) // a long run (> 63)
			}
		}
	}
	data, err := EncodeRLE(img, 3)
	require.NoError(t, err)
	got, err := DecodeRLE(data, 300, 20)
	require.NoError(t, err)
	require.Equal(t, img.Pix, got.Pix)

	_, err = EncodeRLE(img, 2)
	require.Error(t, err, "a colour outside the palette is refused")
}

func TestDialogueTrackStructure(t *testing.T) {
	sets, err := DialogueSets()
	require.NoError(t, err)
	var buf bytes.Buffer
	require.NoError(t, Write(&buf, VideoWidth, VideoHeight, sets))

	segs := parseSegments(t, buf.Bytes())
	var kinds []byte
	for _, s := range segs {
		kinds = append(kinds, s.kind)
	}
	// Per line: PCS, WDS, PDS, ODS, END, then the clearing PCS, WDS, END.
	one := []byte{segmentPresentation, segmentWindow, segmentPalette, segmentObject, segmentEnd, segmentPresentation, segmentWindow, segmentEnd}
	require.Equal(t, append(append([]byte{}, one...), one...), kinds)

	// Times on the 90 kHz clock, and the bitmap decodes back to text pixels.
	require.Equal(t, uint32(45000), segs[0].pts)  // 0.5 s
	require.Equal(t, uint32(225000), segs[5].pts) // 2.5 s
	ods := segs[3].payload
	require.Equal(t, byte(0xC0), ods[3], "one fragment: first and last")
	w := int(binary.BigEndian.Uint16(ods[7:9]))
	h := int(binary.BigEndian.Uint16(ods[9:11]))
	bitmap, err := DecodeRLE(ods[11:], w, h)
	require.NoError(t, err)
	var text, outline int
	for _, p := range bitmap.Pix {
		switch p {
		case IndexText:
			text++
		case IndexOutline:
			outline++
		}
	}
	require.Greater(t, text, 1000, "the sentence is drawn")
	require.Greater(t, outline, 1000, "with an outline")
}

func TestSignTrackHasTwoObjects(t *testing.T) {
	sets, err := SignSets()
	require.NoError(t, err)
	var buf bytes.Buffer
	require.NoError(t, Write(&buf, VideoWidth, VideoHeight, sets))
	segs := parseSegments(t, buf.Bytes())
	require.Equal(t, byte(segmentPresentation), segs[0].kind)
	require.Equal(t, byte(2), segs[0].payload[10], "two composition objects")
	objects := 0
	for _, s := range segs {
		if s.kind == segmentObject {
			objects++
		}
	}
	require.Equal(t, 2, objects)
}

func TestLargeObjectIsFragmented(t *testing.T) {
	// A noisy full-screen bitmap: its RLE data is larger than one segment.
	img := image.NewPaletted(image.Rect(0, 0, 1280, 200), nil)
	for i := range img.Pix {
		img.Pix[i] = uint8(i % 3)
	}
	var buf bytes.Buffer
	require.NoError(t, Write(&buf, VideoWidth, VideoHeight, []DisplaySet{{
		Start: 0, End: 1e9, Palette: []Color{Transparent, White, Black},
		Objects: []Object{{X: 0, Y: 0, Bitmap: img}},
	}}))
	var data []byte
	var flags []byte
	for _, s := range parseSegments(t, buf.Bytes()) {
		if s.kind != segmentObject {
			continue
		}
		flags = append(flags, s.payload[3])
		if s.payload[3]&0x80 != 0 {
			data = append(data, s.payload[11:]...)
		} else {
			data = append(data, s.payload[4:]...)
		}
	}
	require.Greater(t, len(flags), 1)
	require.Equal(t, byte(0x80), flags[0])
	require.Equal(t, byte(0x40), flags[len(flags)-1])
	got, err := DecodeRLE(data, 1280, 200)
	require.NoError(t, err)
	require.Equal(t, img.Pix, got.Pix)
}

func TestWriteRefusesBadSets(t *testing.T) {
	img := image.NewPaletted(image.Rect(0, 0, 16, 16), nil)
	obj := Object{Bitmap: img}
	var buf bytes.Buffer
	require.Error(t, Write(&buf, 1280, 720, []DisplaySet{{Start: 2, End: 1, Palette: []Color{White}, Objects: []Object{obj}}}))
	require.Error(t, Write(&buf, 1280, 720, []DisplaySet{{Start: 0, End: 1, Palette: []Color{White}}}))
	require.Error(t, Write(&buf, 8, 8, []DisplaySet{{Start: 0, End: 1, Palette: []Color{White}, Objects: []Object{obj}}}))
}
