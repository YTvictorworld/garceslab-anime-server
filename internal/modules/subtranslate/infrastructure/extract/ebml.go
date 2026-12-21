package extract

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Matroska element IDs (with the length marker, as they appear in the file).
const (
	idEBML    = 0x1A45DFA3
	idSegment = 0x18538067

	idSeekHead     = 0x114D9B74
	idSeek         = 0x4DBB
	idSeekID       = 0x53AB
	idSeekPosition = 0x53AC

	idInfo           = 0x1549A966
	idTimestampScale = 0x2AD7B1
	idDuration       = 0x4489

	idTracks          = 0x1654AE6B
	idTrackEntry      = 0xAE
	idTrackNumber     = 0xD7
	idTrackUID        = 0x73C5
	idTrackType       = 0x83
	idFlagEnabled     = 0xB9
	idFlagDefault     = 0x88
	idFlagForced      = 0x55AA
	idDefaultDuration = 0x23E383
	idCodecID         = 0x86
	idCodecPrivate    = 0x63A2
	idLanguage        = 0x22B59C
	idLanguageBCP47   = 0x22B59D
	idName            = 0x536E

	idContentEncodings     = 0x6D80
	idContentEncoding      = 0x6240
	idContentEncodingOrder = 0x5031
	idContentEncodingScope = 0x5032
	idContentEncodingType  = 0x5033
	idContentCompression   = 0x5034
	idContentCompAlgo      = 0x4254
	idContentCompSettings  = 0x4255
	idContentEncryption    = 0x5035

	idChapters          = 0x1043A770
	idEditionEntry      = 0x45B9
	idChapterAtom       = 0xB6
	idChapterTimeStart  = 0x91
	idChapterTimeEnd    = 0x92
	idChapterFlagHidden = 0x98
	idChapterEnabled    = 0x4598
	idChapterDisplay    = 0x80
	idChapString        = 0x85

	idCluster       = 0x1F43B675
	idTimestamp     = 0xE7
	idSimpleBlock   = 0xA3
	idBlockGroup    = 0xA0
	idBlock         = 0xA1
	idBlockDuration = 0x9B

	idCues                = 0x1C53BB6B
	idCuePoint            = 0xBB
	idCueTime             = 0xB3
	idCueTrackPositions   = 0xB7
	idCueTrack            = 0xF7
	idCueClusterPosition  = 0xF1
	idCueRelativePosition = 0xF0
	idCueDuration         = 0xB2

	idAttachments = 0x1941A469
	idTags        = 0x1254C367
	idVoid        = 0xEC
	idCRC32       = 0xBF
)

// trackTypeSubtitle is the TrackType of subtitle tracks.
const trackTypeSubtitle = 17

// unknownSize is the size of an element whose size field is all ones (live streams, some
// muxers write clusters this way).
const unknownSize = -1

// maxHeaderLen is the longest element header: a 4-byte ID and an 8-byte size.
const maxHeaderLen = 12

// errShort means the buffer ends before the element header (or element) does: read more.
var errShort = errors.New("extract: short buffer")

// errInvalid means the bytes are not a valid EBML element header.
var errInvalid = errors.New("extract: invalid EBML")

// elemHeader is an element's ID, data size (unknownSize if unknown) and header length.
type elemHeader struct {
	id   uint32
	size int64
	hlen int
}

// total is the length of the whole element (header + data); only for known sizes.
func (h elemHeader) total() int64 { return int64(h.hlen) + h.size }

// vintLen is the length of a variable-size integer from its first byte (0 if invalid).
func vintLen(b byte) int {
	for i := 0; i < 8; i++ {
		if b&(0x80>>i) != 0 {
			return i + 1
		}
	}
	return 0
}

// readID reads an element ID (1–4 bytes, marker kept).
func readID(b []byte) (uint32, int, error) {
	if len(b) == 0 {
		return 0, 0, errShort
	}
	n := vintLen(b[0])
	if n == 0 || n > 4 {
		return 0, 0, errInvalid
	}
	if len(b) < n {
		return 0, 0, errShort
	}
	var id uint32
	for i := 0; i < n; i++ {
		id = id<<8 | uint32(b[i])
	}
	return id, n, nil
}

// readSize reads an element data size (1–8 bytes, marker removed); all ones is unknownSize.
func readSize(b []byte) (int64, int, error) {
	if len(b) == 0 {
		return 0, 0, errShort
	}
	n := vintLen(b[0])
	if n == 0 {
		return 0, 0, errInvalid
	}
	if len(b) < n {
		return 0, 0, errShort
	}
	v := uint64(b[0]) & (0xFF >> n)
	allOnes := v == uint64(0xFF>>n)
	for i := 1; i < n; i++ {
		v = v<<8 | uint64(b[i])
		if b[i] != 0xFF {
			allOnes = false
		}
	}
	if allOnes {
		return unknownSize, n, nil
	}
	if v > math.MaxInt64/2 {
		return 0, 0, errInvalid
	}
	return int64(v), n, nil
}

// readHeader reads an element header at the start of b.
func readHeader(b []byte) (elemHeader, error) {
	id, n, err := readID(b)
	if err != nil {
		return elemHeader{}, err
	}
	size, m, err := readSize(b[n:])
	if err != nil {
		return elemHeader{}, err
	}
	return elemHeader{id: id, size: size, hlen: n + m}, nil
}

// readUint reads a big-endian unsigned integer element value (0–8 bytes).
func readUint(b []byte) uint64 {
	var v uint64
	for i := 0; i < len(b) && i < 8; i++ {
		v = v<<8 | uint64(b[i])
	}
	return v
}

// readFloat reads a float element value (0, 4 or 8 bytes).
func readFloat(b []byte) float64 {
	switch len(b) {
	case 4:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(b)))
	case 8:
		return math.Float64frombits(binary.BigEndian.Uint64(b))
	}
	return 0
}

// readString reads a string element value (trailing NULs are padding).
func readString(b []byte) string {
	for len(b) > 0 && b[len(b)-1] == 0 {
		b = b[:len(b)-1]
	}
	return string(b)
}

// eachChild calls fn for every child of a master element whose data is b. Children must
// have known sizes and fit in b; a child that runs past the end is corruption.
func eachChild(b []byte, fn func(id uint32, data []byte) error) error {
	for p := 0; p < len(b); {
		h, err := readHeader(b[p:])
		if err != nil {
			return fmt.Errorf("%w: child header at %d", ErrCorrupt, p)
		}
		if h.size == unknownSize || h.total() > int64(len(b)-p) {
			return fmt.Errorf("%w: child 0x%X at %d overruns its parent", ErrCorrupt, h.id, p)
		}
		start := p + h.hlen
		end := start + int(h.size)
		if err := fn(h.id, b[start:end]); err != nil {
			return err
		}
		p = end
	}
	return nil
}

// isTopLevel reports whether id is a Segment child (or a new EBML stream): an
// unknown-size cluster ends where one of these starts.
func isTopLevel(id uint32) bool {
	switch id {
	case idCluster, idCues, idTags, idChapters, idAttachments, idSeekHead, idInfo, idTracks, idEBML, idSegment:
		return true
	}
	return false
}
