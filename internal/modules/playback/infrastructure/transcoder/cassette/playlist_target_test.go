package cassette

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The variant playlist's target duration is the longest segment rounded up (HLS requires it to be
// at least every segment's length), never under 4: segments copied from a file are cut on its
// keyframes, up to 15 s apart. It was always 4.
func TestVariantPlaylistTargetDuration(t *testing.T) {
	for _, tc := range []struct {
		name      string
		keyframes []float64
		duration  float64
		want      string
	}{
		{"2 s segments", []float64{0, 2, 4, 6}, 8, "#EXT-X-TARGETDURATION:4\n"},
		{"a 10.4 s gap (x264's default at 23.976 fps)", []float64{0, 10.427, 20.854}, 25, "#EXT-X-TARGETDURATION:11\n"},
		{"15 s gaps", []float64{0, 15, 30}, 40, "#EXT-X-TARGETDURATION:15\n"},
		{"the last segment is the longest", []float64{0, 2, 4}, 16.2, "#EXT-X-TARGETDURATION:13\n"},
		{"just over a second", []float64{0, 5.0004, 10}, 12, "#EXT-X-TARGETDURATION:5\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pl := GenerateVariantPlaylist(completeKeyframeIndex("h", tc.keyframes), tc.duration, "tok")
			require.Contains(t, pl, tc.want)
			require.True(t, strings.HasPrefix(pl, "#EXTM3U\n#EXT-X-VERSION:6\n"))
			require.True(t, strings.HasSuffix(pl, "#EXT-X-ENDLIST"))
			require.Equal(t, len(tc.keyframes), strings.Count(pl, "#EXTINF:"))
			require.Contains(t, pl, "segment-0.ts?token=tok\n")
		})
	}
}
