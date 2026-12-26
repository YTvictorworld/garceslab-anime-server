package extract

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"seanime/internal/modules/subtranslate/domain"
)

// maxDecodedBlock caps a zlib-inflated subtitle block (a zip bomb would be gigabytes).
const maxDecodedBlock = 4 << 20

// block is a parsed Block or SimpleBlock.
type block struct {
	track    uint64
	timecode int16 // relative to the cluster timestamp, in ticks
	laced    bool
	payload  []byte
	duration int64 // BlockDuration in ticks, -1 if absent
}

// parseBlockBody parses the data of a Block or SimpleBlock element.
func parseBlockBody(b []byte) (block, error) {
	tn, n, err := readSize(b)
	if err != nil || tn == unknownSize || len(b) < n+3 {
		return block{}, fmt.Errorf("%w: block header", ErrCorrupt)
	}
	flags := b[n+2]
	return block{
		track:    uint64(tn),
		timecode: int16(uint16(b[n])<<8 | uint16(b[n+1])),
		laced:    flags&0x06 != 0,
		payload:  b[n+3:],
		duration: -1,
	}, nil
}

// blockTrack reads only the track number of a Block/SimpleBlock body (it may be cut short).
func blockTrack(b []byte) (uint64, bool) {
	tn, _, err := readSize(b)
	if err != nil || tn == unknownSize {
		return 0, false
	}
	return uint64(tn), true
}

// parseBlockElement parses a SimpleBlock, Block or BlockGroup element (id, data).
func parseBlockElement(id uint32, data []byte) (block, error) {
	switch id {
	case idSimpleBlock, idBlock:
		return parseBlockBody(data)
	case idBlockGroup:
		var blk block
		found := false
		dur := int64(-1)
		err := eachChild(data, func(id uint32, v []byte) error {
			switch id {
			case idBlock:
				b, err := parseBlockBody(v)
				if err != nil {
					return err
				}
				blk, found = b, true
			case idBlockDuration:
				dur = int64(readUint(v))
			}
			return nil
		})
		if err != nil {
			return block{}, err
		}
		if !found {
			return block{}, fmt.Errorf("%w: block group without a block", ErrCorrupt)
		}
		blk.duration = dur
		return blk, nil
	}
	return block{}, fmt.Errorf("%w: element 0x%X is not a block", ErrCorrupt, id)
}

// groupTrack reads the track number of a BlockGroup from its first bytes (the Block is
// normally the first child); ok is false when it can't tell from these bytes.
func groupTrack(data []byte) (uint64, bool) {
	for p := 0; p < len(data); {
		h, err := readHeader(data[p:])
		if err != nil || h.size == unknownSize {
			return 0, false
		}
		if h.id == idBlock {
			return blockTrack(data[p+h.hlen:])
		}
		p += int(h.total())
	}
	return 0, false
}

// decodeAll undoes the track's content encodings of the given scope (1 blocks, 2 codec
// private), in decoding order.
func decodeAll(encs []contentEncoding, scope uint64, b []byte) ([]byte, error) {
	for _, e := range encs {
		if e.scope&scope == 0 {
			continue
		}
		if e.typ != 0 {
			return nil, ErrUnsupportedEncoding
		}
		switch e.algo {
		case 3: // header stripping
			out := make([]byte, 0, len(e.settings)+len(b))
			out = append(out, e.settings...)
			b = append(out, b...)
		case 0: // zlib
			r, err := zlib.NewReader(bytes.NewReader(b))
			if err != nil {
				return nil, fmt.Errorf("%w: zlib block", ErrCorrupt)
			}
			out, err := io.ReadAll(io.LimitReader(r, maxDecodedBlock+1))
			_ = r.Close()
			if err != nil || len(out) > maxDecodedBlock {
				return nil, fmt.Errorf("%w: zlib block", ErrCorrupt)
			}
			b = out
		default:
			return nil, ErrUnsupportedEncoding
		}
	}
	return b, nil
}

// checkEncodings tells early whether the track's block encodings can be decoded.
func checkEncodings(encs []contentEncoding) error {
	for _, e := range encs {
		if e.scope&1 == 0 {
			continue
		}
		if e.typ != 0 || (e.algo != 0 && e.algo != 3) {
			return ErrUnsupportedEncoding
		}
	}
	return nil
}

// makeLine builds the event of a block payload. ASS/SSA payloads are
// "ReadOrder,Layer,Style,Name,MarginL,MarginR,MarginV,Effect,Text" (only the first 8 commas
// split: the text may have commas); SRT/WebVTT payloads are only the text and take readOrder.
func makeLine(codec string, payload []byte, start, end time.Duration, readOrder int) domain.Line {
	text := strings.TrimRight(string(payload), "\x00\r\n")
	if !domain.IsASSCodec(codec) {
		return domain.Line{ReadOrder: readOrder, Start: start, End: end, Text: text}
	}
	f := strings.SplitN(text, ",", 9)
	if len(f) < 9 {
		// Not the Matroska ASS layout: keep the text rather than lose the event.
		return domain.Line{ReadOrder: readOrder, Start: start, End: end, Text: text}
	}
	ro, ok := atoi(f[0])
	if !ok {
		ro = readOrder
	}
	layer, _ := atoi(f[1]) // SSA has "Marked=0" here: layer 0
	ml, _ := atoi(f[4])
	mr, _ := atoi(f[5])
	mv, _ := atoi(f[6])
	return domain.Line{
		ReadOrder: ro,
		Start:     start,
		End:       end,
		Layer:     layer,
		Style:     strings.TrimSpace(f[2]),
		Name:      strings.TrimSpace(f[3]),
		MarginL:   ml,
		MarginR:   mr,
		MarginV:   mv,
		Effect:    strings.TrimSpace(f[7]),
		Text:      f[8],
	}
}

// atoi parses a decimal field leniently ("Marked=1" → 1, spaces trimmed).
func atoi(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '='); i >= 0 {
		s = s[i+1:]
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}
