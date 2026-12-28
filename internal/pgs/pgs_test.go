package pgs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"math/rand/v2"
	"runtime"
	"testing"
	"time"

	"seanime/internal/testutil/pgsfixture"

	"github.com/stretchr/testify/require"
)

// supSegment is one segment of a .sup stream, in the form a Matroska block carries it (type,
// size, payload: the .sup header "PG" + PTS + DTS stripped).
type supSegment struct {
	kind byte
	raw  []byte // type + size + payload
}

// splitSup splits a .sup stream into its segments.
func splitSup(t *testing.T, sup []byte) []supSegment {
	t.Helper()
	var out []supSegment
	for len(sup) > 0 {
		require.GreaterOrEqual(t, len(sup), 13)
		require.Equal(t, "PG", string(sup[:2]))
		size := int(binary.BigEndian.Uint16(sup[11:13]))
		require.GreaterOrEqual(t, len(sup), 13+size)
		out = append(out, supSegment{kind: sup[10], raw: append([]byte(nil), sup[10:13+size]...)})
		sup = sup[13+size:]
	}
	return out
}

// displaySets groups segments into display sets (each ends with an END segment), each one packet
// as a Matroska block holds it.
func displaySets(segs []supSegment) [][]byte {
	var out [][]byte
	var cur []byte
	for _, s := range segs {
		cur = append(cur, s.raw...)
		if s.kind == SegEND {
			out = append(out, cur)
			cur = nil
		}
	}
	return out
}

func writeSup(t *testing.T, sets []pgsfixture.DisplaySet) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, pgsfixture.Write(&buf, pgsfixture.VideoWidth, pgsfixture.VideoHeight, sets))
	return buf.Bytes()
}

// ycbcrToRGBA is the conversion parsePDS makes, written out for the expected colours.
func ycbcrToRGBA(c pgsfixture.Color) color.RGBA {
	yf, crf, cbf := float64(c.Y)-16, float64(c.Cr)-128, float64(c.Cb)-128
	return color.RGBA{
		R: clamp(1.164*yf + 1.596*crf),
		G: clamp(1.164*yf - 0.813*crf - 0.391*cbf),
		B: clamp(1.164*yf + 2.018*cbf),
		A: c.Alpha,
	}
}

// requireSameBitmap checks a decoded object against the fixture's bitmap: every pixel's palette
// index and the palette's colours.
func requireSameBitmap(t *testing.T, want *image.Paletted, palette []pgsfixture.Color, got image.Image) {
	t.Helper()
	img, ok := got.(*image.Paletted)
	require.True(t, ok, "a decoded object is a paletted image")
	wb := want.Bounds()
	require.Equal(t, wb.Dx(), img.Bounds().Dx())
	require.Equal(t, wb.Dy(), img.Bounds().Dy())
	for y := 0; y < wb.Dy(); y++ {
		for x := 0; x < wb.Dx(); x++ {
			if w, g := want.ColorIndexAt(wb.Min.X+x, wb.Min.Y+y), img.ColorIndexAt(x, y); w != g {
				t.Fatalf("pixel (%d,%d): index %d, want %d", x, y, g, w)
			}
		}
	}
	for i, c := range palette {
		require.Equal(t, ycbcrToRGBA(c), img.Palette[i], "palette entry %d", i)
	}
}

// The decoder gives back exactly the bitmaps the generated test videos' PGS tracks were drawn
// from (pgsfixture: the Go font's sentences), with their positions, and sees the empty display
// set that clears the screen.
func TestDecodesTheFixturesKnownBitmaps(t *testing.T) {
	dialogue, err := pgsfixture.DialogueSets()
	require.NoError(t, err)
	signs, err := pgsfixture.SignSets()
	require.NoError(t, err)

	for name, sets := range map[string][]pgsfixture.DisplaySet{"dialogue": dialogue, "signs": signs} {
		t.Run(name, func(t *testing.T) {
			packets := displaySets(splitSup(t, writeSup(t, sets)))
			require.Len(t, packets, 2*len(sets), "each subtitle and the set that clears it")
			d := NewPgsDecoder()
			for i, set := range sets {
				// One segment at a time, so a set's every object comes back (DecodePacket returns
				// the last image of a packet).
				var images []image.Image
				for _, seg := range splitSegments(t, packets[2*i]) {
					img, err := d.DecodePacket(seg)
					require.NoError(t, err)
					if img != nil {
						images = append(images, img)
					}
				}
				require.Len(t, images, len(set.Objects))
				comp := d.GetCurrentComposition()
				require.NotNil(t, comp)
				require.EqualValues(t, pgsfixture.VideoWidth, comp.Width)
				require.EqualValues(t, pgsfixture.VideoHeight, comp.Height)
				require.Len(t, comp.Objects, len(set.Objects))
				for j, obj := range set.Objects {
					requireSameBitmap(t, obj.Bitmap, set.Palette, images[j])
					require.EqualValues(t, obj.X, comp.Objects[j].X)
					require.EqualValues(t, obj.Y, comp.Objects[j].Y)
				}
				require.False(t, d.IsClearCommand())

				img, err := d.DecodePacket(packets[2*i+1])
				require.NoError(t, err)
				require.Nil(t, img)
				require.True(t, d.IsClearCommand())
			}
		})
	}

	// A whole display set as one packet (how a Matroska block carries it) gives its last object.
	d := NewPgsDecoder()
	packets := displaySets(splitSup(t, writeSup(t, dialogue)))
	img, err := d.DecodePacket(packets[0])
	require.NoError(t, err)
	requireSameBitmap(t, dialogue[0].Objects[0].Bitmap, dialogue[0].Palette, img)
}

func splitSegments(t *testing.T, packet []byte) [][]byte {
	t.Helper()
	var out [][]byte
	for len(packet) > 0 {
		require.GreaterOrEqual(t, len(packet), 3)
		size := int(binary.BigEndian.Uint16(packet[1:3]))
		out = append(out, packet[:3+size])
		packet = packet[3+size:]
	}
	return out
}

// noisyBitmap is a bitmap whose run-length data is far over one segment's 64 KiB, so its object
// is split over several ODS segments.
func noisyBitmap(w, h int, seed uint64) *image.Paletted {
	r := rand.New(rand.NewPCG(seed, seed))
	img := image.NewPaletted(image.Rect(0, 0, w, h), nil)
	for i := range img.Pix {
		img.Pix[i] = uint8(r.IntN(3))
	}
	return img
}

// An object split over several segments decodes to its bitmap. Seanime's decoder read the
// continuation segments as if they repeated the first one's length, width and height, and
// dropped 7 bytes of bitmap data from each: a large sign came out garbled.
func TestDecodesObjectsSplitOverSeveralSegments(t *testing.T) {
	bitmap := noisyBitmap(1200, 300, 1)
	palette := []pgsfixture.Color{pgsfixture.Transparent, pgsfixture.White, pgsfixture.Black}
	sets := []pgsfixture.DisplaySet{{Start: 0, End: 1e9, Palette: palette, Objects: []pgsfixture.Object{{X: 0, Y: 0, Bitmap: bitmap}}}}
	segs := splitSup(t, writeSup(t, sets))
	ods := 0
	for _, s := range segs {
		if s.kind == SegODS {
			ods++
		}
	}
	require.Greater(t, ods, 2, "the object needs a first, a middle and a last segment")

	d := NewPgsDecoder()
	img, err := d.DecodePacket(displaySets(segs)[0])
	require.NoError(t, err)
	requireSameBitmap(t, bitmap, palette, img)
	require.NotNil(t, d.GetObject(0), "a completed object is remembered by id")
}

// segment builds a segment of the given type.
func segment(kind byte, payload []byte) []byte {
	out := []byte{kind, byte(len(payload) >> 8), byte(len(payload))}
	return append(out, payload...)
}

// odsFirst is the first (or only, with last set) segment of an object.
func odsFirst(id uint16, last bool, declared uint32, w, h uint16, data []byte) []byte {
	flag := byte(0x80)
	if last {
		flag |= 0x40
	}
	p := []byte{byte(id >> 8), byte(id), 0, flag, byte(declared >> 16), byte(declared >> 8), byte(declared),
		byte(w >> 8), byte(w), byte(h >> 8), byte(h)}
	return segment(SegODS, append(p, data...))
}

// odsNext is a middle or last segment of an object.
func odsNext(id uint16, last bool, data []byte) []byte {
	flag := byte(0x00)
	if last {
		flag = 0x40
	}
	return segment(SegODS, append([]byte{byte(id >> 8), byte(id), 0, flag}, data...))
}

// pcs is a presentation composition with n objects.
func pcs(state byte, n int) []byte {
	p := []byte{0x07, 0x80, 0x04, 0x38, 0x10, 0, 1, state, 0, 0, byte(n)}
	for i := range n {
		p = append(p, byte(i>>8), byte(i), 0, 0, 0, 10, 0, 10)
	}
	return segment(SegPCS, p)
}

// rleLines is valid run-length data of h lines of w transparent pixels.
func rleLines(w, h int) []byte {
	var out []byte
	for range h {
		out = append(out, 0x00, 0x40|byte(w>>8), byte(w), 0x00, 0x00)
	}
	return out
}

// Objects over the size limits are refused before anything is allocated for them: Seanime's
// decoder allocated width × height bytes for whatever the segment said (up to 65535 × 65535,
// 4 GiB, from 11 bytes).
func TestRefusesObjectsOverTheLimits(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h uint16
		want error
	}{
		{"wider than 1920", MaxObjectWidth + 1, 100, ErrTooLarge},
		{"taller than 1080", 100, MaxObjectHeight + 1, ErrTooLarge},
		{"4000 x 4000", 4000, 4000, ErrTooLarge},
		{"65535 x 65535", 0xFFFF, 0xFFFF, ErrTooLarge},
		{"no width", 0, 10, ErrMalformed},
		{"no height", 10, 0, ErrMalformed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, last := range []bool{true, false} {
				d := NewPgsDecoder()
				allocs := testing.AllocsPerRun(1, func() {
					_, err := d.DecodePacket(odsFirst(1, last, 0xFFFFFF, tc.w, tc.h, []byte{0, 0}))
					require.ErrorIs(t, err, tc.want)
				})
				require.Less(t, allocs, 20.0)
				require.Nil(t, d.currentObject)
			}
		})
	}

	// The largest object allowed decodes.
	d := NewPgsDecoder()
	img, err := d.DecodePacket(odsFirst(1, true, 0, MaxObjectWidth, MaxObjectHeight, rleLines(MaxObjectWidth, MaxObjectHeight)))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, MaxObjectWidth, MaxObjectHeight), img.Bounds())
}

// An object's data is capped: its declared length (24 bits, up to 16 MiB) may not pass the cap,
// sizes no buffer, and its segments may carry no more than it declares.
func TestCapsObjectDataAcrossSegments(t *testing.T) {
	d := NewPgsDecoder()
	_, err := d.DecodePacket(odsFirst(7, false, 0xFFFFFF, 1920, 1080, []byte{0, 0}))
	require.ErrorIs(t, err, ErrTooLarge, "16 MiB declared")
	require.Nil(t, d.currentObject)

	_, err = d.DecodePacket(odsFirst(7, false, MaxObjectDataBytes+4, 1920, 1080, []byte{0, 0}))
	require.NoError(t, err)
	require.NotNil(t, d.currentObject)
	require.LessOrEqual(t, cap(d.currentObject.Data), 64, "the declared length sizes no buffer")

	chunk := make([]byte, 0xFFFF-4)
	var last error
	for range MaxObjectDataBytes/len(chunk) + 2 {
		if _, last = d.DecodePacket(odsNext(7, false, chunk)); last != nil {
			break
		}
	}
	require.ErrorIs(t, last, ErrMalformed, "more than the declared length")
	require.Nil(t, d.currentObject, "the oversized object is dropped")

	_, err = d.DecodePacket(odsFirst(9, false, 4+4, 10, 1, []byte{0, 0, 0}))
	require.NoError(t, err)
	_, err = d.DecodePacket(odsNext(9, true, []byte{0, 0}))
	require.ErrorIs(t, err, ErrMalformed, "5 bytes where 4 were declared")
	_, err = d.DecodePacket(odsFirst(9, false, 4+1, 10, 1, []byte{0, 0}))
	require.ErrorIs(t, err, ErrMalformed, "the first segment carries more than declared")

	// Continuations of an object that never started (or of another id) are ignored.
	img, err := d.DecodePacket(odsNext(7, true, chunk))
	require.NoError(t, err)
	require.Nil(t, img)
	_, err = d.DecodePacket(odsFirst(8, false, 4+4, 10, 1, []byte{0x00, 0x0A}))
	require.NoError(t, err)
	img, err = d.DecodePacket(odsNext(9, true, []byte{0, 0}))
	require.NoError(t, err)
	require.Nil(t, img)
	img, err = d.DecodePacket(odsNext(8, true, []byte{0, 0}))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, 10, 1), img.Bounds())
}

// bytesAllocated is how many bytes f allocates.
func bytesAllocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A packet of thousands of 14-byte "first segment" objects declaring 16 MiB each made the
// decoder allocate (and zero) 4 MiB per segment: 1.8 s for one 64 KiB packet, minutes for a
// compressed 16 MiB one. Now the declared length sizes nothing and a packet holds at most
// MaxObjectSegmentsPerPacket object segments.
func TestCraftedObjectSegmentsCostLittle(t *testing.T) {
	for name, declared := range map[string]uint32{"16 MiB declared": 0xFFFFFF, "nothing declared": 4, "a full object declared": MaxObjectDataBytes + 4} {
		t.Run(name, func(t *testing.T) {
			var packet []byte
			for range 4681 {
				packet = append(packet, odsFirst(1, false, declared, 1, 1, nil)...)
			}
			var err error
			start := time.Now()
			n := bytesAllocated(func() { _, err = NewPgsDecoder().DecodePacket(packet) })
			require.Error(t, err)
			require.Less(t, n, uint64(1<<20), "allocated %d bytes", n)
			require.Less(t, time.Since(start), time.Second)
		})
	}
}

// A composition listing more objects than the limit is refused; one packet may decode at most
// MaxObjectsPerPacket bitmaps (a few bytes each make a full-size one); the objects remembered by
// id are capped and forgotten at the next epoch.
func TestCapsObjectCounts(t *testing.T) {
	d := NewPgsDecoder()
	_, err := d.DecodePacket(pcs(CompStateNormal, MaxCompositionObjects+1))
	require.ErrorIs(t, err, ErrTooLarge)
	_, err = d.DecodePacket(pcs(CompStateNormal, 2))
	require.NoError(t, err)

	var packet []byte
	for i := range MaxObjectsPerPacket + 1 {
		packet = append(packet, odsFirst(uint16(i), true, 0, 8, 8, rleLines(8, 8))...)
	}
	_, err = d.DecodePacket(packet)
	require.ErrorIs(t, err, ErrTooLarge)
	img, err := d.DecodePacket(packet[:len(packet)-len(odsFirst(0, true, 0, 8, 8, rleLines(8, 8)))])
	require.NoError(t, err)
	require.NotNil(t, img)

	for i := range 3 * MaxStoredObjects {
		_, err := d.DecodePacket(append(odsFirst(uint16(i), false, uint32(len(rleLines(8, 8))+4), 8, 8, rleLines(8, 4)), odsNext(uint16(i), true, rleLines(8, 4))...))
		require.NoError(t, err)
	}
	require.Len(t, d.objects, MaxStoredObjects)
	_, err = d.DecodePacket(pcs(CompStateEpochStart, 0))
	require.NoError(t, err)
	require.Empty(t, d.objects, "a new epoch forgets the last one's objects")
}

// An image keeps the colours it was decoded with: a later palette segment (the next subtitle's)
// used to change it, because every image shared the decoder's palette.
func TestImagesKeepTheirPalette(t *testing.T) {
	d := NewPgsDecoder()
	_, err := d.DecodePacket(segment(SegPDS, []byte{0, 0, 1, 235, 128, 128, 255}))
	require.NoError(t, err)
	img, err := d.DecodePacket(odsFirst(1, true, 0, 2, 1, []byte{1, 1, 0, 0}))
	require.NoError(t, err)
	before := img.At(0, 0)
	_, err = d.DecodePacket(segment(SegPDS, []byte{0, 1, 1, 16, 128, 128, 255}))
	require.NoError(t, err)
	require.Equal(t, before, img.At(0, 0))
	require.NotEqual(t, before, d.Palette[1])
}

// Truncated and contradictory segments give an error, never a panic.
func TestMalformedSegments(t *testing.T) {
	for name, packet := range map[string][]byte{
		"segment longer than the packet": {SegPCS, 0x00, 0x20, 1, 2, 3},
		"short PCS":                      segment(SegPCS, []byte{1, 2, 3}),
		"short PDS":                      segment(SegPDS, []byte{1}),
		"short WDS":                      segment(SegWDS, nil),
		"short ODS":                      segment(SegODS, []byte{0, 1, 0}),
		"first ODS without its size":     segment(SegODS, []byte{0, 1, 0, 0x80, 0, 0}),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewPgsDecoder().DecodePacket(packet)
			require.Error(t, err)
		})
	}
	// Run-length data shorter or longer than the bitmap, or ending inside an escape, is decoded
	// as far as it goes.
	for _, rle := range [][]byte{nil, {0}, {0, 0x40}, {0, 0xC0, 1}, {0, 0xFF, 0xFF, 1, 1, 1, 1}, bytes.Repeat([]byte{1}, 100)} {
		_, err := NewPgsDecoder().DecodePacket(odsFirst(1, true, 0, 4, 4, rle))
		if err != nil {
			require.False(t, errors.Is(err, ErrTooLarge))
		}
	}
}

// fuzzPackets splits fuzz input into packets: each starts with a 2-byte length.
func fuzzPackets(data []byte) [][]byte {
	var out [][]byte
	for len(data) >= 2 {
		n := int(binary.BigEndian.Uint16(data))
		data = data[2:]
		n = min(n, len(data))
		out = append(out, data[:n])
		data = data[n:]
	}
	return out
}

func fuzzInput(packets ...[]byte) []byte {
	var out []byte
	for _, p := range packets {
		out = append(out, byte(len(p)>>8), byte(len(p)))
		out = append(out, p...)
	}
	return out
}

// FuzzDecodePacket feeds packets from untrusted files to one decoder: it never panics, every
// image it returns is within the limits, and the state it keeps stays bounded.
func FuzzDecodePacket(f *testing.F) {
	dialogue, err := pgsfixture.DialogueSets()
	if err != nil {
		f.Fatal(err)
	}
	var sup bytes.Buffer
	if err := pgsfixture.Write(&sup, pgsfixture.VideoWidth, pgsfixture.VideoHeight, dialogue[:1]); err != nil {
		f.Fatal(err)
	}
	var packets [][]byte
	var cur []byte
	b := sup.Bytes()
	for len(b) >= 13 {
		size := int(binary.BigEndian.Uint16(b[11:13]))
		if len(b) < 13+size {
			break
		}
		cur = append(cur, b[10:13+size]...)
		if b[10] == SegEND {
			packets = append(packets, cur)
			cur = nil
		}
		b = b[13+size:]
	}
	f.Add(fuzzInput(packets...))
	f.Add(fuzzInput(pcs(CompStateEpochStart, 2), odsFirst(1, false, 100, 16, 2, []byte{0, 0x10}), odsNext(1, true, []byte{0, 0, 0, 0x10, 0, 0})))
	f.Add(fuzzInput(segment(SegPDS, []byte{0, 0, 1, 235, 128, 128, 255}), odsFirst(1, true, 0, 2, 2, []byte{1, 1, 0, 0, 0, 0x82, 1, 0, 0})))
	f.Add(fuzzInput(odsFirst(1, true, 0, 0xFFFF, 0xFFFF, nil)))

	f.Fuzz(func(t *testing.T, data []byte) {
		d := NewPgsDecoder()
		for _, p := range fuzzPackets(data) {
			img, _ := d.DecodePacket(p)
			if img != nil {
				b := img.Bounds()
				if b.Dx() <= 0 || b.Dy() <= 0 || b.Dx() > MaxObjectWidth || b.Dy() > MaxObjectHeight {
					t.Fatalf("image %v outside the limits", b)
				}
			}
			if d.currentObject != nil && (len(d.currentObject.Data) > MaxObjectDataBytes || cap(d.currentObject.Data) > MaxObjectDataBytes) {
				t.Fatalf("object data %d (cap %d) over the limit", len(d.currentObject.Data), cap(d.currentObject.Data))
			}
			if len(d.objects) > MaxStoredObjects {
				t.Fatalf("%d objects remembered", len(d.objects))
			}
			if c := d.GetCurrentComposition(); c != nil && len(c.Objects) > MaxCompositionObjects {
				t.Fatalf("%d composition objects", len(c.Objects))
			}
			_ = ListPgsSegments(p)
			_ = d.IsClearCommand()
		}
	})
}

// FuzzDecodeRLE decodes any run-length data into any bitmap within the limits without a panic or
// a write past the bitmap.
func FuzzDecodeRLE(f *testing.F) {
	f.Add(rleLines(16, 2), uint16(16), uint16(2))
	f.Add([]byte{0, 0xFF, 0xFF, 7, 0, 0, 1, 2, 3}, uint16(3), uint16(3))
	f.Add([]byte{0, 0}, uint16(1), uint16(1))
	f.Fuzz(func(t *testing.T, data []byte, w, h uint16) {
		width := int(w%MaxObjectWidth) + 1
		height := int(h%64) + 1
		pix := make([]byte, width*height+8)
		for i := width * height; i < len(pix); i++ {
			pix[i] = 0xAA
		}
		_ = decodeRLE(data, pix[:width*height], width, height)
		for i := width * height; i < len(pix); i++ {
			if pix[i] != 0xAA {
				t.Fatalf("wrote past the bitmap at %d", i)
			}
		}
	})
}

// A 15-byte object declaring 1920×1080 with one byte of data allocated and decoded a full bitmap
// (about 26 s of CPU per MiB of such objects). Data too short for the object's lines is now
// refused before anything is allocated: a MiB of them costs almost nothing.
func TestCraftedFullSizeObjectsCostLittle(t *testing.T) {
	tiny := odsFirst(1, true, 0, MaxObjectWidth, MaxObjectHeight, []byte{1})
	var packets [][]byte
	for total := 0; total < 1<<20; total += len(tiny) {
		packets = append(packets, tiny)
	}
	d := NewPgsDecoder()
	start := time.Now()
	n := bytesAllocated(func() {
		for _, p := range packets {
			_, err := d.DecodePacket(p)
			require.ErrorIs(t, err, ErrMalformed)
		}
	})
	require.Less(t, time.Since(start), 2*time.Second, "a MiB of crafted objects")
	require.Less(t, n, uint64(64<<20), "allocated %d bytes for %d objects", n, len(packets))
}

// One packet decodes at most two full-size bitmaps (MaxPixelsPerPacket): the third is refused
// before its bitmap is allocated.
func TestPixelsPerPacketAreCapped(t *testing.T) {
	full := odsFirst(1, true, 0, MaxObjectWidth, MaxObjectHeight, rleLines(MaxObjectWidth, MaxObjectHeight))
	d := NewPgsDecoder()
	img, err := d.DecodePacket(append(append([]byte{}, full...), full...))
	require.NoError(t, err)
	require.NotNil(t, img)
	var decErr error
	n := bytesAllocated(func() { _, decErr = d.DecodePacket(append(append(append([]byte{}, full...), full...), full...)) })
	require.ErrorIs(t, decErr, ErrTooLarge)
	require.Less(t, n, uint64(3*MaxObjectWidth*MaxObjectHeight), "the third bitmap was never allocated")
	// The next packet starts its own count.
	_, err = d.DecodePacket(full)
	require.NoError(t, err)
}
