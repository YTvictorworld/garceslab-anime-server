package domain

import (
	"errors"
	"fmt"
)

// Reading the video's profile and bit depth from the track's CodecPrivate (plan #100, §3.2): the
// decoder configuration record a Matroska file stores in its header (avcC for H.264, hvcC for
// HEVC, av1C for AV1). The server already has the header, so it knows whether a release is
// Hi10p or HEVC Main 10 without ffprobe reading the file over the network.

// VideoProfile is a codec's profile, compared together with the codec (H.264 and HEVC both
// have a "main").
type VideoProfile string

const (
	ProfileUnknown VideoProfile = ""

	// H.264 (profile_idc).
	ProfileH264Baseline VideoProfile = "baseline" // 66
	ProfileH264Main     VideoProfile = "main"     // 77
	ProfileH264Extended VideoProfile = "extended" // 88
	ProfileH264High     VideoProfile = "high"     // 100
	ProfileH264High10   VideoProfile = "high10"   // 110, "Hi10p"
	ProfileH264High422  VideoProfile = "high422"  // 122
	ProfileH264High444  VideoProfile = "high444"  // 244, and 44 (CAVLC 4:4:4 Intra)

	// HEVC (general_profile_idc).
	ProfileHEVCMain      VideoProfile = "main"       // 1
	ProfileHEVCMain10    VideoProfile = "main10"     // 2
	ProfileHEVCMainStill VideoProfile = "main-still" // 3
	ProfileHEVCRExt      VideoProfile = "rext"       // 4: format range extensions (4:2:2, 4:4:4, 12-bit)
	ProfileHEVCSCC       VideoProfile = "scc"        // 9: screen content

	// AV1 (seq_profile).
	ProfileAV1Main         VideoProfile = "main"         // 0
	ProfileAV1High         VideoProfile = "high"         // 1
	ProfileAV1Professional VideoProfile = "professional" // 2

	// ProfileOther is a profile number the server doesn't name.
	ProfileOther VideoProfile = "other"
)

// VideoFormat is what the codec's configuration record says about the video.
type VideoFormat struct {
	Profile VideoProfile
	// ProfileIDC is the raw profile number (H.264 profile_idc, HEVC general_profile_idc, AV1
	// seq_profile), kept for the logs.
	ProfileIDC int
	// BitDepth is the luma bit depth (8, 10, 12); 0 when the record doesn't say.
	BitDepth int
}

var (
	// ErrCodecPrivateShort is returned when the record is shorter than its fixed part.
	ErrCodecPrivateShort = errors.New("codec private data is too short")
	// ErrCodecPrivateFormat is returned when the data isn't a configuration record of the
	// expected version (for example Annex-B start codes, 00 00 01, which some muxers store).
	ErrCodecPrivateFormat = errors.New("codec private data is not a configuration record this parser reads")
	// ErrCodecPrivateUnsupported is returned for a codec whose record isn't read.
	ErrCodecPrivateUnsupported = errors.New("codec private data of this codec is not read")
)

// ParseCodecPrivate reads the profile and bit depth of a video track from its CodecPrivate.
func ParseCodecPrivate(codec VideoCodec, data []byte) (VideoFormat, error) {
	switch codec {
	case VideoH264:
		return parseAVCC(data)
	case VideoHEVC:
		return parseHVCC(data)
	case VideoAV1:
		return parseAV1C(data)
	}
	return VideoFormat{}, fmt.Errorf("%w: %s", ErrCodecPrivateUnsupported, codec)
}

// h264ChromaProfile reports whether an H.264 profile_idc carries chroma_format_idc and the bit
// depths in its SPS (and in the avcC extension). From the H.264 spec, 7.3.2.1.1.
func h264ChromaProfile(idc int) bool {
	switch idc {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		return true
	}
	return false
}

func h264Profile(idc int) VideoProfile {
	switch idc {
	case 66:
		return ProfileH264Baseline
	case 77:
		return ProfileH264Main
	case 88:
		return ProfileH264Extended
	case 100:
		return ProfileH264High
	case 110:
		return ProfileH264High10
	case 122:
		return ProfileH264High422
	case 244, 44:
		return ProfileH264High444
	}
	return ProfileOther
}

// parseAVCC reads an AVCDecoderConfigurationRecord (ISO/IEC 14496-15, 5.3.3.1):
//
//	[0] configurationVersion  [1] AVCProfileIndication (profile_idc)  [2] constraint flags
//	[3] level  [4] lengthSizeMinusOne  [5] numOfSequenceParameterSets (low 5 bits)
//	then each SPS: a 16-bit length and the NAL unit; then the PPS the same way; then, for the
//	chroma profiles, chroma_format, bit_depth_luma_minus8, bit_depth_chroma_minus8.
//
// The bit depth comes from the first SPS (always present in practice), else from the record's
// extension (not every muxer writes it), else from the profile: High 10 and High 4:2:2 are
// 10-bit by definition of how they are used, the 8-bit profiles are 8-bit.
func parseAVCC(b []byte) (VideoFormat, error) {
	if len(b) < 6 {
		return VideoFormat{}, ErrCodecPrivateShort
	}
	if b[0] != 1 { // configurationVersion
		return VideoFormat{}, ErrCodecPrivateFormat
	}
	idc := int(b[1])
	f := VideoFormat{Profile: h264Profile(idc), ProfileIDC: idc}

	pos := 6
	numSPS := int(b[5] & 0x1f)
	var firstSPS []byte
	for i := 0; i < numSPS; i++ {
		nal, next, ok := lengthPrefixed(b, pos)
		if !ok {
			return f.withH264Fallback(), nil
		}
		if firstSPS == nil {
			firstSPS = nal
		}
		pos = next
	}
	if depth, ok := spsBitDepth(firstSPS); ok {
		f.BitDepth = depth
		return f, nil
	}
	// The PPS, then the extension.
	if pos < len(b) {
		numPPS := int(b[pos])
		pos++
		for i := 0; i < numPPS; i++ {
			_, next, ok := lengthPrefixed(b, pos)
			if !ok {
				return f.withH264Fallback(), nil
			}
			pos = next
		}
		if h264ChromaProfile(idc) && pos+3 <= len(b) {
			f.BitDepth = int(b[pos+1]&0x07) + 8
			return f, nil
		}
	}
	return f.withH264Fallback(), nil
}

func (f VideoFormat) withH264Fallback() VideoFormat {
	switch {
	case f.ProfileIDC == 110 || f.ProfileIDC == 122:
		f.BitDepth = 10
	case !h264ChromaProfile(f.ProfileIDC) || f.ProfileIDC == 100:
		f.BitDepth = 8
	}
	return f
}

// lengthPrefixed returns the NAL unit at pos (a 16-bit big-endian length, then the bytes) and
// the position after it.
func lengthPrefixed(b []byte, pos int) ([]byte, int, bool) {
	if pos+2 > len(b) {
		return nil, 0, false
	}
	n := int(b[pos])<<8 | int(b[pos+1])
	start := pos + 2
	if start+n > len(b) {
		return nil, 0, false
	}
	return b[start : start+n], start + n, true
}

// spsBitDepth reads bit_depth_luma_minus8 from an H.264 sequence parameter set NAL unit
// (H.264 7.3.2.1.1): the NAL header, profile_idc, the constraint flags, level_idc,
// seq_parameter_set_id (ue), then, for the chroma profiles, chroma_format_idc (ue),
// separate_colour_plane_flag when it is 3, and bit_depth_luma_minus8 (ue).
func spsBitDepth(nal []byte) (int, bool) {
	if len(nal) < 4 || nal[0]&0x1f != 7 {
		return 0, false
	}
	rbsp := unescapeRBSP(nal[1:])
	idc := int(rbsp[0])
	if !h264ChromaProfile(idc) {
		return 8, true
	}
	r := bitReader{data: rbsp, pos: 24} // after profile_idc, the flags and level_idc
	if _, ok := r.ue(); !ok {           // seq_parameter_set_id
		return 0, false
	}
	chroma, ok := r.ue()
	if !ok {
		return 0, false
	}
	if chroma == 3 {
		if _, ok := r.bit(); !ok { // separate_colour_plane_flag
			return 0, false
		}
	}
	depth, ok := r.ue()
	if !ok || depth > 6 {
		return 0, false
	}
	return int(depth) + 8, true
}

// unescapeRBSP removes the emulation prevention bytes (00 00 03 → 00 00).
func unescapeRBSP(b []byte) []byte {
	out := make([]byte, 0, len(b))
	zeros := 0
	for _, c := range b {
		if zeros >= 2 && c == 3 {
			zeros = 0
			continue
		}
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
		out = append(out, c)
	}
	return out
}

// bitReader reads bits most significant first and Exp-Golomb codes.
type bitReader struct {
	data []byte
	pos  int // in bits
}

func (r *bitReader) bit() (uint, bool) {
	if r.pos >= len(r.data)*8 {
		return 0, false
	}
	v := uint(r.data[r.pos/8]>>(7-r.pos%8)) & 1
	r.pos++
	return v, true
}

// ue reads an unsigned Exp-Golomb code (H.264 9.1).
func (r *bitReader) ue() (uint, bool) {
	zeros := 0
	for {
		b, ok := r.bit()
		if !ok {
			return 0, false
		}
		if b == 1 {
			break
		}
		zeros++
		if zeros > 31 {
			return 0, false
		}
	}
	var v uint
	for i := 0; i < zeros; i++ {
		b, ok := r.bit()
		if !ok {
			return 0, false
		}
		v = v<<1 | b
	}
	return (1 << zeros) - 1 + v, true
}

func hevcProfile(idc int) VideoProfile {
	switch idc {
	case 1:
		return ProfileHEVCMain
	case 2:
		return ProfileHEVCMain10
	case 3:
		return ProfileHEVCMainStill
	case 4:
		return ProfileHEVCRExt
	case 9:
		return ProfileHEVCSCC
	}
	return ProfileOther
}

// parseHVCC reads an HEVCDecoderConfigurationRecord (ISO/IEC 14496-15, 8.3.3.1):
//
//	[0] configurationVersion  [1] profile_space(2) tier(1) profile_idc(5)
//	[2..5] general_profile_compatibility_flags  [6..11] constraint flags  [12] level
//	[13..14] min_spatial_segmentation  [15] parallelismType  [16] chromaFormat
//	[17] bitDepthLumaMinus8 (low 3 bits)  [18] bitDepthChromaMinus8  [19..22] …
//
// A profile_idc of 0 (seen in some old encodes) falls back to the first profile the
// compatibility flags name.
func parseHVCC(b []byte) (VideoFormat, error) {
	if len(b) < 23 {
		return VideoFormat{}, ErrCodecPrivateShort
	}
	if b[0] != 1 { // configurationVersion
		return VideoFormat{}, ErrCodecPrivateFormat
	}
	idc := int(b[1] & 0x1f)
	if idc == 0 {
		flags := uint32(b[2])<<24 | uint32(b[3])<<16 | uint32(b[4])<<8 | uint32(b[5])
		for j := 1; j < 32; j++ {
			if flags&(1<<(31-j)) != 0 {
				idc = j
				break
			}
		}
	}
	return VideoFormat{
		Profile:    hevcProfile(idc),
		ProfileIDC: idc,
		BitDepth:   int(b[17]&0x07) + 8,
	}, nil
}

// parseAV1C reads an AV1CodecConfigurationRecord (AV1 ISOBMFF binding, 2.3.3):
//
//	[0] marker(1) version(7)  [1] seq_profile(3) seq_level_idx_0(5)
//	[2] seq_tier_0(1) high_bitdepth(1) twelve_bit(1) monochrome(1) …
func parseAV1C(b []byte) (VideoFormat, error) {
	if len(b) < 4 {
		return VideoFormat{}, ErrCodecPrivateShort
	}
	if b[0] != 0x81 { // marker and version 1
		return VideoFormat{}, ErrCodecPrivateFormat
	}
	idc := int(b[1] >> 5)
	f := VideoFormat{ProfileIDC: idc, BitDepth: 8}
	switch idc {
	case 0:
		f.Profile = ProfileAV1Main
	case 1:
		f.Profile = ProfileAV1High
	case 2:
		f.Profile = ProfileAV1Professional
	default:
		f.Profile = ProfileOther
	}
	if b[2]&0x40 != 0 { // high_bitdepth
		f.BitDepth = 10
		if idc == 2 && b[2]&0x20 != 0 { // twelve_bit
			f.BitDepth = 12
		}
	}
	return f, nil
}
