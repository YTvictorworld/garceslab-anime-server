package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCodecString(t *testing.T) {
	cases := []struct {
		name  string
		codec VideoCodec
		hex   string
		want  string
	}{
		{"H.264 High L4.0", VideoH264, "01640028ffe1", "avc1.640028"},
		{"H.264 High 10 (libx264 record)", VideoH264, "016e000dffe10019676e000da6cd94141fb011000003000100000300300f14299601000668ebe3cb22c0fdfafa00", "avc1.6e000d"},
		{"H.264 Constrained Baseline", VideoH264, "0142c00dffe1", "avc1.42c00d"},
		{"HEVC Main 10, libx265 record", VideoHEVC, "0102200000009000000000003cf000fcfdfafa00000f04", "hvc1.2.4.L60.90"},
		{"HEVC Main, libx265 record", VideoHEVC, "0101600000009000000000003cf000fcfdf8f800000f04", "hvc1.1.6.L60.90"},
		{"HEVC Main 10 L120 high tier, B0", VideoHEVC, "012220000000b000000000007800000000000000000000", "hvc1.2.4.H120.B0"},
		{"HEVC profile space 1", VideoHEVC, "014120000000b000000000007800000000000000000000", "hvc1.A1.4.L120.B0"},
		{"AV1 Main 10-bit (SVT-AV1 record)", VideoAV1, "81004c000a0b0200000561e7fde017c202", "av01.0.00M.10"},
		{"AV1 Main L4.0 8-bit high tier", VideoAV1, "81088c00", "av01.0.08H.08"},
		{"Annex-B H.264", VideoH264, "0000000167640028", ""},
		{"short HEVC", VideoHEVC, "0102", ""},
		{"VP9", VideoVP9, "01020304", ""},
	}
	for _, c := range cases {
		require.Equal(t, c.want, CodecString(c.codec, mustHex(t, c.hex)), c.name)
	}
}
