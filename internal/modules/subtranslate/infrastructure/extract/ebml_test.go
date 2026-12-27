package extract

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadSizeAndID(t *testing.T) {
	id, n, err := readID([]byte{0x1F, 0x43, 0xB6, 0x75, 0x00})
	require.NoError(t, err)
	assert.Equal(t, uint32(idCluster), id)
	assert.Equal(t, 4, n)

	size, n, err := readSize([]byte{0x81})
	require.NoError(t, err)
	assert.Equal(t, int64(1), size)
	assert.Equal(t, 1, n)

	size, n, err = readSize([]byte{0x40, 0x02})
	require.NoError(t, err)
	assert.Equal(t, int64(2), size)
	assert.Equal(t, 2, n)

	size, n, err = readSize([]byte{0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF})
	require.NoError(t, err)
	assert.Equal(t, int64(unknownSize), size)
	assert.Equal(t, 8, n)

	size, _, err = readSize([]byte{0xFF})
	require.NoError(t, err)
	assert.Equal(t, int64(unknownSize), size, "1-byte all ones is unknown too")

	_, _, err = readSize([]byte{0x00})
	assert.ErrorIs(t, err, errInvalid)
	_, _, err = readSize([]byte{0x10, 0x00})
	assert.ErrorIs(t, err, errShort)
	_, _, err = readID([]byte{0x08, 0, 0, 0, 0})
	assert.ErrorIs(t, err, errInvalid, "IDs are at most 4 bytes")

	// The test writer's encoding round-trips.
	for _, v := range []int{0, 1, 126, 127, 128, 16382, 16383, 1 << 20, 1 << 40} {
		got, _, err := readSize(ebmlSize(v))
		require.NoError(t, err)
		assert.Equal(t, int64(v), got, "size %d", v)
	}
}

func TestMergeSpans(t *testing.T) {
	got := mergeSpans([]span{{100, 200}, {0, 50}, {150, 300}, {1000, 1100}, {5000, 5100}}, 800, 4000)
	assert.Equal(t, []span{{0, 1100}, {5000, 5100}}, got)

	got = mergeSpans([]span{{0, 100}, {200, 300}, {400, 500}}, 1000, 350)
	assert.Equal(t, []span{{0, 300}, {400, 500}}, got, "a merged read stays within maxRead")
}

func TestMakeLine(t *testing.T) {
	l := makeLine("S_TEXT/ASS", "", []byte("12,1,Default,Ana,1,2,3,fx,Hola, qué, tal\x00"), time.Second, 2*time.Second, 99)
	assert.Equal(t, 12, l.ReadOrder)
	assert.Equal(t, 1, l.Layer)
	assert.Equal(t, "Default", l.Style)
	assert.Equal(t, "Ana", l.Name)
	assert.Equal(t, [3]int{1, 2, 3}, [3]int{l.MarginL, l.MarginR, l.MarginV})
	assert.Equal(t, "fx", l.Effect)
	assert.Equal(t, "Hola, qué, tal", l.Text)

	l = makeLine("S_TEXT/SSA", "", []byte("3,Marked=0,Default,,0000,0000,0000,,Hi"), 0, 0, 0)
	assert.Equal(t, 3, l.ReadOrder)
	assert.Equal(t, 0, l.Layer)
	assert.Equal(t, "Hi", l.Text)

	l = makeLine("S_TEXT/UTF8", "", []byte("<i>Hola</i>, amigo\r\n"), time.Second, 3*time.Second, 7)
	assert.Equal(t, 7, l.ReadOrder)
	assert.Equal(t, "<i>Hola</i>, amigo", l.Text)
	assert.Empty(t, l.Style)

	l = makeLine("S_TEXT/ASS", "", []byte("broken"), 0, 0, 4)
	assert.Equal(t, "broken", l.Text, "a payload without the fields keeps its text")
	assert.Equal(t, 4, l.ReadOrder)

	// Test-server run: a track whose [Events] Format has five fields stores
	// "ReadOrder,Layer,Style,Text"; the whole raw line was taken for the text and translated
	// with its prefix ("1,0,Predeterminado,...").
	header := "[Script Info]\nScriptType: v4.00+\n\n[Events]\nFormat: Layer, Start, End, Style, Text\n"
	l = makeLine("S_TEXT/ASS", header, []byte("11,0,Default,C-Call an ambulance, now!\x00"), time.Second, 2*time.Second, 99)
	assert.Equal(t, "C-Call an ambulance, now!", l.Text)
	assert.Equal(t, 11, l.ReadOrder)
	assert.Equal(t, "Default", l.Style)
	assert.Equal(t, 0, l.Layer)
	assert.Empty(t, l.Name)
}

func TestParseContentRange(t *testing.T) {
	s, e, total, ok := parseContentRange("bytes 10-19/100")
	assert.True(t, ok)
	assert.Equal(t, [3]int64{10, 19, 100}, [3]int64{s, e, total})
	_, _, total, ok = parseContentRange("bytes 0-0/*")
	assert.True(t, ok)
	assert.Equal(t, int64(-1), total)
	_, _, _, ok = parseContentRange("items 0-1/2")
	assert.False(t, ok)
}

func TestLacedBlockSkipped(t *testing.T) {
	blk, err := parseBlockBody(blockBody(2, 10, 0x02, []byte("x")))
	require.NoError(t, err)
	assert.True(t, blk.laced)
	assert.Equal(t, uint64(2), blk.track)
	assert.Equal(t, int16(10), blk.timecode)
}
