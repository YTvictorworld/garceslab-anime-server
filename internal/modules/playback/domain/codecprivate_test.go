package domain

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"
)

// Records written by ffmpeg 7/8 (libx264, libx265, SVT-AV1) for a 320x240 test pattern: the whole
// avcC and av1C, and the fixed 23-byte part of hvcC (the rest is parameter sets and SEI the
// parser doesn't read). ffprobe's answer for each file is in the case name.
func TestParseCodecPrivate_RealRecords(t *testing.T) {
	cases := []struct {
		name    string
		codec   VideoCodec
		hex     string
		profile VideoProfile
		idc     int
		depth   int
	}{
		{"Constrained Baseline yuv420p", VideoH264, "0142c00dffe100186742c00dd90141fb011000000300100000030300f142a48001000568cb83cb20", ProfileH264Baseline, 66, 8},
		{"Main yuv420p", VideoH264, "014d400dffe10018674d400deca0a0fd80880000030008000003018078a14cb001000568ebe3cb20", ProfileH264Main, 77, 8},
		{"High yuv420p", VideoH264, "0164000dffe100196764000dacd94141fb011000000300100000030300f142996001000668ebe3cb22c0fdf8f800", ProfileH264High, 100, 8},
		{"High 10 yuv420p10le (Hi10p)", VideoH264, "016e000dffe10019676e000da6cd94141fb011000003000100000300300f14299601000668ebe3cb22c0fdfafa00", ProfileH264High10, 110, 10},
		{"High 4:2:2 yuv422p10le", VideoH264, "017a000dffe10019677a000db6cd94141fb011000003000100000300300f14299601000668ebe3cb22c0fefafa00", ProfileH264High422, 122, 10},
		{"High 4:4:4 Predictive yuv444p10le", VideoH264, "01f4000dffe1001967f4000d90d9b28283f60220000003002000000601e28532c001000668ebe3c44844fffafa00", ProfileH264High444, 244, 10},
		{"HEVC Main yuv420p", VideoHEVC, "0101600000009000000000003cf000fcfdf8f800000f04", ProfileHEVCMain, 1, 8},
		{"HEVC Main 10 yuv420p10le", VideoHEVC, "0102200000009000000000003cf000fcfdfafa00000f04", ProfileHEVCMain10, 2, 10},
		{"HEVC Rext yuv422p12le", VideoHEVC, "0104080000009908000000003cf000fcfefcfc00000f04", ProfileHEVCRExt, 4, 12},
		{"AV1 Main yuv420p10le", VideoAV1, "81004c000a0b0200000561e7fde017c202", ProfileAV1Main, 0, 10},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, err := hex.DecodeString(c.hex)
			require.NoError(t, err)
			f, err := ParseCodecPrivate(c.codec, b)
			require.NoError(t, err)
			require.Equal(t, VideoFormat{Profile: c.profile, ProfileIDC: c.idc, BitDepth: c.depth}, f)
		})
	}
}

// bitWriter writes bits most significant first and Exp-Golomb codes, to build SPS units.
type bitWriter struct {
	out  []byte
	bits int
}

func (w *bitWriter) bit(b uint) {
	if w.bits%8 == 0 {
		w.out = append(w.out, 0)
	}
	if b != 0 {
		w.out[len(w.out)-1] |= 1 << (7 - w.bits%8)
	}
	w.bits++
}

func (w *bitWriter) ue(v uint) {
	v++
	n := 0
	for x := v; x > 1; x >>= 1 {
		n++
	}
	for i := 0; i < n; i++ {
		w.bit(0)
	}
	for i := n; i >= 0; i-- {
		w.bit((v >> i) & 1)
	}
}

// escape adds emulation prevention bytes, as an encoder does.
func escape(b []byte) []byte {
	var out []byte
	zeros := 0
	for _, c := range b {
		if zeros >= 2 && c <= 3 {
			out = append(out, 3)
			zeros = 0
		}
		out = append(out, c)
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

// sps builds an H.264 SPS NAL unit up to bit_depth_luma_minus8 (the rest is padding).
func sps(profileIDC byte, spsID, chroma uint, depth int) []byte {
	w := &bitWriter{}
	w.ue(spsID)
	if h264ChromaProfile(int(profileIDC)) {
		w.ue(chroma)
		if chroma == 3 {
			w.bit(0)
		}
		w.ue(uint(depth - 8))
		w.ue(uint(depth - 8)) // chroma depth
	}
	w.bit(1) // stop bit
	rbsp := append([]byte{profileIDC, 0, 0x1e}, w.out...)
	rbsp = append(rbsp, 0, 0, 0, 0) // zero padding that needs escaping
	return append([]byte{0x67}, escape(rbsp)...)
}

// avcc builds an avcC with one SPS, one PPS and, when ext is set, the chroma extension.
func avcc(profileIDC byte, spsUnit []byte, ext []byte) []byte {
	b := []byte{1, profileIDC, 0, 0x1e, 0xff, 0xe1}
	if spsUnit == nil {
		b[5] = 0xe0
	} else {
		b = append(b, byte(len(spsUnit)>>8), byte(len(spsUnit)))
		b = append(b, spsUnit...)
	}
	pps := []byte{0x68, 0xeb, 0xe3, 0xcb, 0x22, 0xc0}
	b = append(b, 1, 0, byte(len(pps)))
	b = append(b, pps...)
	return append(b, ext...)
}

// Every H.264 profile byte, with the bit depth read from the SPS.
func TestParseCodecPrivate_H264ProfileBytes(t *testing.T) {
	cases := []struct {
		idc     byte
		chroma  uint
		depth   int
		profile VideoProfile
	}{
		{66, 1, 8, ProfileH264Baseline},
		{77, 1, 8, ProfileH264Main},
		{88, 1, 8, ProfileH264Extended},
		{100, 1, 8, ProfileH264High},
		{110, 1, 10, ProfileH264High10},
		{110, 1, 8, ProfileH264High10}, // High 10 carrying 8-bit video: the SPS wins
		{122, 2, 10, ProfileH264High422},
		{244, 3, 8, ProfileH264High444},
		{244, 3, 12, ProfileH264High444},
		{244, 1, 14, ProfileH264High444},
		{44, 3, 8, ProfileH264High444},
		{118, 1, 8, ProfileOther}, // Multiview High
	}
	for _, c := range cases {
		for _, id := range []uint{0, 31} { // a long seq_parameter_set_id shifts the bits
			f, err := ParseCodecPrivate(VideoH264, avcc(c.idc, sps(c.idc, id, c.chroma, c.depth), nil))
			require.NoError(t, err)
			require.Equal(t, VideoFormat{Profile: c.profile, ProfileIDC: int(c.idc), BitDepth: c.depth}, f,
				"profile_idc %d, chroma %d, depth %d, sps id %d", c.idc, c.chroma, c.depth, id)
		}
	}
}

// Without a readable SPS the record's extension, then the profile, says the bit depth.
func TestParseCodecPrivate_H264Fallbacks(t *testing.T) {
	cases := []struct {
		name  string
		data  []byte
		want  VideoFormat
		short bool
	}{
		{"no SPS, extension says 10-bit", avcc(100, nil, []byte{0xfd, 0xfa, 0xfa, 0}), VideoFormat{ProfileH264High, 100, 10}, false},
		{"no SPS, extension says 8-bit", avcc(244, nil, []byte{0xff, 0xf8, 0xf8, 0}), VideoFormat{ProfileH264High444, 244, 8}, false},
		{"no SPS, no extension, High 10", avcc(110, nil, nil), VideoFormat{ProfileH264High10, 110, 10}, false},
		{"no SPS, no extension, High 4:2:2", avcc(122, nil, nil), VideoFormat{ProfileH264High422, 122, 10}, false},
		{"no SPS, no extension, High", avcc(100, nil, nil), VideoFormat{ProfileH264High, 100, 8}, false},
		{"no SPS, no extension, Main", avcc(77, nil, nil), VideoFormat{ProfileH264Main, 77, 8}, false},
		{"no SPS, no extension, High 4:4:4: unknown", avcc(244, nil, nil), VideoFormat{ProfileH264High444, 244, 0}, false},
		{"SPS length past the end", []byte{1, 110, 0, 0x1e, 0xff, 0xe1, 0x00, 0x40, 0x67}, VideoFormat{ProfileH264High10, 110, 10}, false},
		{"SPS that isn't an SPS, no extension", avcc(100, []byte{0x68, 1, 2, 3}, nil), VideoFormat{ProfileH264High, 100, 8}, false},
		{"truncated SPS, extension", avcc(110, []byte{0x67, 110, 0, 0x1e}, []byte{0xfd, 0xfa, 0xfa, 0}), VideoFormat{ProfileH264High10, 110, 10}, false},
		{"header only", []byte{1, 100, 0, 0x1e, 0xff}, VideoFormat{}, true},
		{"empty", nil, VideoFormat{}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, err := ParseCodecPrivate(VideoH264, c.data)
			if c.short {
				require.ErrorIs(t, err, ErrCodecPrivateShort)
				return
			}
			require.NoError(t, err)
			require.Equal(t, c.want, f)
		})
	}
}

func hvcc(profileByte byte, compat [4]byte, lumaByte byte) []byte {
	b := make([]byte, 23)
	b[0] = 1
	b[1] = profileByte
	copy(b[2:6], compat[:])
	b[12] = 0x5d
	b[16] = 0xfd
	b[17] = lumaByte
	b[18] = lumaByte
	return b
}

// Every HEVC profile byte (profile_space and tier bits included) and bit depth byte.
func TestParseCodecPrivate_HEVCProfileBytes(t *testing.T) {
	cases := []struct {
		name    string
		data    []byte
		profile VideoProfile
		idc     int
		depth   int
	}{
		{"Main", hvcc(0x01, [4]byte{0x60}, 0xf8), ProfileHEVCMain, 1, 8},
		{"Main, high tier", hvcc(0x21, [4]byte{0x60}, 0xf8), ProfileHEVCMain, 1, 8},
		{"Main 10", hvcc(0x02, [4]byte{0x20}, 0xfa), ProfileHEVCMain10, 2, 10},
		{"Main 10, high tier", hvcc(0x22, [4]byte{0x20}, 0xfa), ProfileHEVCMain10, 2, 10},
		{"Main Still Picture", hvcc(0x03, [4]byte{0x10}, 0xf8), ProfileHEVCMainStill, 3, 8},
		{"Rext 12-bit", hvcc(0x04, [4]byte{0x08}, 0xfc), ProfileHEVCRExt, 4, 12},
		{"SCC", hvcc(0x09, [4]byte{0x00, 0x40}, 0xf8), ProfileHEVCSCC, 9, 8},
		{"unknown profile 7", hvcc(0x07, [4]byte{}, 0xf8), ProfileOther, 7, 8},
		{"profile 0, compatible with Main 10", hvcc(0x00, [4]byte{0x20}, 0xfa), ProfileHEVCMain10, 2, 10},
		{"profile 0, compatible with Main and Main 10", hvcc(0x00, [4]byte{0x60}, 0xf8), ProfileHEVCMain, 1, 8},
		{"profile 0, no flags", hvcc(0x00, [4]byte{}, 0xf8), ProfileOther, 0, 8},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, err := ParseCodecPrivate(VideoHEVC, c.data)
			require.NoError(t, err)
			require.Equal(t, VideoFormat{Profile: c.profile, ProfileIDC: c.idc, BitDepth: c.depth}, f)
		})
	}
	_, err := ParseCodecPrivate(VideoHEVC, make([]byte, 22))
	require.ErrorIs(t, err, ErrCodecPrivateShort)
}

// Every AV1 seq_profile and bit depth flag combination.
func TestParseCodecPrivate_AV1ProfileBytes(t *testing.T) {
	cases := []struct {
		b1, b2  byte
		profile VideoProfile
		idc     int
		depth   int
	}{
		{0x08, 0x0c, ProfileAV1Main, 0, 8},
		{0x08, 0x4c, ProfileAV1Main, 0, 10},
		{0x08, 0x6c, ProfileAV1Main, 0, 10}, // twelve_bit only counts in Professional
		{0x28, 0x00, ProfileAV1High, 1, 8},
		{0x28, 0x40, ProfileAV1High, 1, 10},
		{0x48, 0x40, ProfileAV1Professional, 2, 10},
		{0x48, 0x60, ProfileAV1Professional, 2, 12},
		{0x68, 0x00, ProfileOther, 3, 8},
	}
	for _, c := range cases {
		f, err := ParseCodecPrivate(VideoAV1, []byte{0x81, c.b1, c.b2, 0})
		require.NoError(t, err)
		require.Equal(t, VideoFormat{Profile: c.profile, ProfileIDC: c.idc, BitDepth: c.depth}, f, "%#x %#x", c.b1, c.b2)
	}
	_, err := ParseCodecPrivate(VideoAV1, []byte{0x81, 0, 0})
	require.ErrorIs(t, err, ErrCodecPrivateShort)
}

// Data that isn't a configuration record of the expected version reads as unknown, not as a
// made-up profile: Annex-B start codes (some muxers store the parameter sets that way), another
// record version, an av1C without its marker.
func TestParseCodecPrivate_NotARecord(t *testing.T) {
	annexB := mustHex(t, "000000016764001facd9405005bb011000000300100000030300f18319600000000168ebe3cb22c0")
	cases := []struct {
		name  string
		codec VideoCodec
		data  []byte
	}{
		{"H.264 Annex-B (4-byte start code)", VideoH264, annexB},
		{"H.264 Annex-B (3-byte start code)", VideoH264, annexB[1:]},
		{"avcC version 2", VideoH264, append([]byte{2}, avcc(100, nil, nil)[1:]...)},
		{"HEVC Annex-B", VideoHEVC, append(mustHex(t, "0000000140010c01ffff016000000300900000030000030078959809"), make([]byte, 8)...)},
		{"hvcC version 0", VideoHEVC, append([]byte{0}, hvcc(0x02, [4]byte{0x20}, 0xfa)[1:]...)},
		{"av1C without its marker", VideoAV1, []byte{0x01, 0x08, 0x4c, 0}},
		{"av1C version 2", VideoAV1, []byte{0x82, 0x08, 0x4c, 0}},
	}
	for _, c := range cases {
		_, err := ParseCodecPrivate(c.codec, c.data)
		require.ErrorIs(t, err, ErrCodecPrivateFormat, c.name)
	}
	s := DescribeSource(SourceHeader{Tracks: []HeaderTrack{{Number: 1, Type: HeaderTrackVideo, CodecID: "V_MPEG4/ISO/AVC", CodecPrivate: annexB}}})
	require.Equal(t, ProfileUnknown, s.Video.Profile)
	require.Zero(t, s.Video.BitDepth)
}

func TestParseCodecPrivate_OtherCodecs(t *testing.T) {
	for _, c := range []VideoCodec{VideoVP9, VideoVP8, VideoMPEG2, VideoOther} {
		_, err := ParseCodecPrivate(c, []byte{1, 2, 3, 4})
		require.ErrorIs(t, err, ErrCodecPrivateUnsupported, string(c))
	}
}

func TestUnescapeRBSP(t *testing.T) {
	require.Equal(t, []byte{0, 0, 0, 0, 0, 1}, unescapeRBSP([]byte{0, 0, 3, 0, 0, 3, 0, 1}))
	require.Equal(t, []byte{0, 3, 0, 0}, unescapeRBSP([]byte{0, 3, 0, 0}))
}

// The parser reads untrusted headers: no input may make it panic.
func FuzzParseCodecPrivate(f *testing.F) {
	f.Add(avcc(110, sps(110, 0, 1, 10), nil))
	f.Add(hvcc(0x02, [4]byte{0x20}, 0xfa))
	f.Add([]byte{0x81, 0x08, 0x4c, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, c := range []VideoCodec{VideoH264, VideoHEVC, VideoAV1} {
			_, _ = ParseCodecPrivate(c, b)
		}
	})
}
