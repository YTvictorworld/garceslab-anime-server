package mkvparser

import (
	"bytes"
	"compress/zlib"
	"testing"

	"github.com/stretchr/testify/require"
)

func deflate(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	_, err := zw.Write(data)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// A compressed subtitle packet is inflated up to a limit: a few KiB of zlib data that expand to
// gigabytes (a crafted file) are skipped instead of read into memory. Seanime read them whole.
func TestDecompressSubtitleIsCapped(t *testing.T) {
	small := []byte("Dialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,Hello")
	got, ok := decompressSubtitle(deflate(t, small))
	require.True(t, ok)
	require.Equal(t, small, got)

	exact := bytes.Repeat([]byte{1}, maxSubtitlePacketBytes)
	got, ok = decompressSubtitle(deflate(t, exact))
	require.True(t, ok)
	require.Len(t, got, maxSubtitlePacketBytes)

	bomb := deflate(t, make([]byte, maxSubtitlePacketBytes+1))
	require.Less(t, len(bomb), 64<<10, "the packet itself is small")
	got, ok = decompressSubtitle(bomb)
	require.False(t, ok)
	require.Nil(t, got)

	// Data that isn't zlib (header stripping, or a broken stream) is kept as it is.
	got, ok = decompressSubtitle(small)
	require.True(t, ok)
	require.Equal(t, small, got)
	broken := deflate(t, small)[:8]
	got, ok = decompressSubtitle(broken)
	require.True(t, ok)
	require.Equal(t, broken, got)
}
