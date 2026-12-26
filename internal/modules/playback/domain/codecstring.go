package domain

import (
	"fmt"
	"math/bits"
	"strings"
)

// CodecString returns the video's RFC 6381 codec string ("avc1.640028", "hvc1.2.4.L120.B0",
// "av01.0.08M.10") from its CodecPrivate, as an HLS master playlist's CODECS attribute names
// it when the server copies the video. "" when the record can't be read.
func CodecString(codec VideoCodec, b []byte) string {
	switch codec {
	case VideoH264:
		if len(b) < 4 || b[0] != 1 {
			return ""
		}
		return fmt.Sprintf("avc1.%02x%02x%02x", b[1], b[2], b[3])
	case VideoHEVC:
		if len(b) < 23 || b[0] != 1 {
			return ""
		}
		return hevcCodecString(b)
	case VideoAV1:
		if len(b) < 4 || b[0] != 0x81 {
			return ""
		}
		f, err := parseAV1C(b)
		if err != nil {
			return ""
		}
		tier := "M"
		if b[2]&0x80 != 0 {
			tier = "H"
		}
		return fmt.Sprintf("av01.%d.%02d%s.%02d", f.ProfileIDC, b[1]&0x1f, tier, f.BitDepth)
	}
	return ""
}

// hevcCodecString follows ISO/IEC 14496-15, Annex E.3: the profile space (none, A, B or C) and
// profile, the compatibility flags in reverse bit order (hex), the tier (L or H) and level, then
// the constraint bytes without the trailing zero ones.
func hevcCodecString(b []byte) string {
	var sb strings.Builder
	sb.WriteString("hvc1.")
	if space := b[1] >> 6; space > 0 {
		sb.WriteByte('A' + space - 1)
	}
	fmt.Fprintf(&sb, "%d.", b[1]&0x1f)
	compat := uint32(b[2])<<24 | uint32(b[3])<<16 | uint32(b[4])<<8 | uint32(b[5])
	fmt.Fprintf(&sb, "%X.", bits.Reverse32(compat))
	if b[1]&0x20 != 0 {
		sb.WriteByte('H')
	} else {
		sb.WriteByte('L')
	}
	fmt.Fprintf(&sb, "%d", b[12])
	constraints := b[6:12]
	last := len(constraints)
	for last > 0 && constraints[last-1] == 0 {
		last--
	}
	for _, c := range constraints[:last] {
		fmt.Fprintf(&sb, ".%02X", c)
	}
	return sb.String()
}
