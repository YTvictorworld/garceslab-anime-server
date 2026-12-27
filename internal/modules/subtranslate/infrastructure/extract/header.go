package extract

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	// headRead is the first read of Header: enough for the SeekHead, Info, Tracks and, in most
	// files, Chapters.
	headRead = 2 << 20
	// maxMetaElement caps an Info/Tracks/Chapters/SeekHead element read separately.
	maxMetaElement = 16 << 20
	// maxSeekHeads caps how many SeekHeads (the first one may point to others) are followed.
	maxSeekHeads = 4
)

// TrackInfo is a subtitle track of the file.
type TrackInfo struct {
	Number       uint64
	UID          uint64
	CodecID      string
	CodecPrivate []byte // without trailing NUL (the ASS/SSA header for ASS tracks)
	Language     string // ISO 639-2 ("eng" when the file says nothing, as the spec says)
	LanguageIETF string // BCP 47, when present
	Name         string
	Forced       bool
	Default      bool
}

// Chapter is a chapter of the first edition.
type Chapter struct {
	Start, End time.Duration
	Title      string
}

// Header is what Extract needs from the start of the file, and what callers show (tracks,
// chapters, duration).
type Header struct {
	Tracks   []TrackInfo // subtitle tracks only, in file order
	Chapters []Chapter
	Duration time.Duration

	segStart     int64 // absolute offset of the Segment data (positions are relative to it)
	segEnd       int64 // absolute end of the Segment, -1 if unknown size
	scale        int64 // TimestampScale: nanoseconds per tick
	cuesPos      int64 // absolute offset of Cues, -1 if unknown
	firstCluster int64 // absolute offset of the first Cluster, -1 if not seen
	walkFrom     int64 // absolute offset of the first top-level element not examined, -1 if none
	meta         map[uint64]trackMeta
}

// trackMeta is what Extract needs about a subtitle track besides TrackInfo.
type trackMeta struct {
	codec           string
	encodings       []contentEncoding // in decoding order
	defaultDuration time.Duration
	// header is the track's ASS/SSA header (its CodecPrivate): its [Events] Format says which
	// fields a stored line has (assfmt).
	header string
}

// contentEncoding is a ContentEncoding of a track.
type contentEncoding struct {
	order    uint64
	scope    uint64 // 1 = blocks, 2 = codec private
	typ      uint64 // 0 = compression, 1 = encryption
	algo     uint64 // 0 = zlib, 1 = bzlib, 2 = lzo1x, 3 = header stripping
	settings []byte
}

// Header reads the EBML header, the Segment, the SeekHead, Info, Tracks and Chapters with
// few Range reads: the first 2 MiB, then the SeekHead targets that lie beyond.
func (x *Extractor) Header(ctx context.Context, link Link) (*Header, error) {
	f := x.newFetcher(link)
	defer f.close()
	h, err := x.readHeader(ctx, f)
	x.log.Debug().Int("requests", f.requests).Int64("bytes", f.bytes).Msg("header read")
	return h, err
}

// headerState collects the header while reading.
type headerState struct {
	h          *Header
	seek       map[uint32]int64 // first absolute position of each SeekHead target
	seekHeads  []int64          // SeekHead positions to read
	parsed     map[int64]bool   // positions of elements already parsed
	haveInfo   bool
	haveTracks bool
}

func (x *Extractor) readHeader(ctx context.Context, f *fetcher) (*Header, error) {
	buf, err := f.read(ctx, 0, headRead)
	if err != nil {
		return nil, err
	}
	eh, err := readHeader(buf)
	if err != nil || eh.id != idEBML || eh.size == unknownSize || eh.total() > int64(len(buf)) {
		return nil, ErrNotMatroska
	}
	p := eh.total()
	sh, err := readHeader(buf[p:])
	if err != nil || sh.id != idSegment {
		return nil, ErrNotMatroska
	}
	h := &Header{
		segStart:     p + int64(sh.hlen),
		segEnd:       -1,
		scale:        1_000_000,
		cuesPos:      -1,
		firstCluster: -1,
		walkFrom:     -1,
		meta:         map[uint64]trackMeta{},
	}
	if sh.size != unknownSize {
		h.segEnd = h.segStart + sh.size
	}
	st := &headerState{h: h, seek: map[uint32]int64{}, parsed: map[int64]bool{}}

	// The top-level elements inside the first read.
	pos := h.segStart
	for {
		if h.segEnd >= 0 && pos >= h.segEnd {
			break
		}
		if pos >= int64(len(buf)) {
			if int64(len(buf)) == headRead {
				h.walkFrom = pos
			}
			break
		}
		e, err := readHeader(buf[pos:])
		if err != nil {
			if err == errShort && int64(len(buf)) == headRead {
				h.walkFrom = pos
				break
			}
			return nil, fmt.Errorf("%w: top-level element at %d", ErrCorrupt, pos)
		}
		if e.id == idCluster {
			h.firstCluster = pos
			break
		}
		if e.size == unknownSize {
			return nil, fmt.Errorf("%w: unknown-size top-level element 0x%X", ErrCorrupt, e.id)
		}
		end := pos + e.total()
		if e.id == idCues && h.cuesPos < 0 {
			h.cuesPos = pos
		}
		if end <= int64(len(buf)) {
			if err := st.parseTop(e.id, pos, buf[pos+int64(e.hlen):end]); err != nil {
				return nil, err
			}
		} else {
			// Cut by the end of the first read: read it on its own below.
			switch e.id {
			case idSeekHead:
				st.seekHeads = append(st.seekHeads, pos)
			case idInfo, idTracks, idChapters:
				if _, ok := st.seek[e.id]; !ok {
					st.seek[e.id] = pos
				}
			}
		}
		pos = end
	}

	// Elements the SeekHead points to that were not in the first read.
	for i := 0; i < len(st.seekHeads) && i < maxSeekHeads; i++ {
		if err := st.readAt(ctx, x, f, idSeekHead, st.seekHeads[i]); err != nil {
			return nil, err
		}
	}
	for _, id := range []uint32{idInfo, idTracks, idChapters} {
		if pos, ok := st.seek[id]; ok {
			if err := st.readAt(ctx, x, f, id, pos); err != nil {
				if id == idChapters {
					x.log.Debug().Err(err).Msg("chapters not readable")
					continue
				}
				return nil, err
			}
		}
	}
	if pos, ok := st.seek[idCues]; ok && h.cuesPos < 0 {
		h.cuesPos = pos
	}
	if !st.haveTracks {
		return nil, fmt.Errorf("%w: no Tracks element", ErrCorrupt)
	}
	fillChapterEnds(h.Chapters, h.Duration)
	return h, nil
}

// readAt reads and parses the element at an absolute position, unless it was parsed already.
func (st *headerState) readAt(ctx context.Context, x *Extractor, f *fetcher, want uint32, pos int64) error {
	if st.parsed[pos] {
		return nil
	}
	if (want == idInfo && st.haveInfo) || (want == idTracks && st.haveTracks) {
		return nil
	}
	id, data, err := x.readElement(ctx, f, pos, maxMetaElement)
	if err != nil {
		return err
	}
	if id != want {
		x.log.Debug().Uint32("want", want).Uint32("got", id).Msg("seek head entry points elsewhere")
		return nil
	}
	return st.parseTop(id, pos, data)
}

// parseTop parses a top-level element.
func (st *headerState) parseTop(id uint32, pos int64, data []byte) error {
	if st.parsed[pos] {
		return nil
	}
	st.parsed[pos] = true
	h := st.h
	switch id {
	case idSeekHead:
		return st.parseSeekHead(data)
	case idInfo:
		if st.haveInfo {
			return nil
		}
		st.haveInfo = true
		return parseInfo(h, data)
	case idTracks:
		if st.haveTracks {
			return nil
		}
		st.haveTracks = true
		return parseTracks(h, data)
	case idChapters:
		if h.Chapters != nil {
			return nil
		}
		chapters, err := parseChapters(data)
		if err != nil {
			return err
		}
		h.Chapters = chapters
	}
	return nil
}

func (st *headerState) parseSeekHead(data []byte) error {
	return eachChild(data, func(id uint32, seek []byte) error {
		if id != idSeek {
			return nil
		}
		var target uint32
		pos := int64(-1)
		err := eachChild(seek, func(id uint32, v []byte) error {
			switch id {
			case idSeekID:
				target = uint32(readUint(v))
			case idSeekPosition:
				p := readUint(v)
				if p < math.MaxInt64/2 {
					pos = int64(p)
				}
			}
			return nil
		})
		if err != nil || target == 0 || pos < 0 {
			return nil // a broken entry is skipped, not fatal
		}
		abs := st.h.segStart + pos
		if target == idSeekHead {
			for _, p := range st.seekHeads {
				if p == abs {
					return nil
				}
			}
			st.seekHeads = append(st.seekHeads, abs)
			return nil
		}
		if _, ok := st.seek[target]; !ok {
			st.seek[target] = abs
		}
		return nil
	})
}

func parseInfo(h *Header, data []byte) error {
	var duration float64
	err := eachChild(data, func(id uint32, v []byte) error {
		switch id {
		case idTimestampScale:
			if s := readUint(v); s > 0 && s < math.MaxInt32 {
				h.scale = int64(s)
			}
		case idDuration:
			duration = readFloat(v)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if duration > 0 && !math.IsInf(duration, 0) && !math.IsNaN(duration) {
		h.Duration = time.Duration(duration * float64(h.scale))
	}
	return nil
}

func parseTracks(h *Header, data []byte) error {
	return eachChild(data, func(id uint32, entry []byte) error {
		if id != idTrackEntry {
			return nil
		}
		t := TrackInfo{Language: "eng", Default: true}
		var typ uint64
		var meta trackMeta
		err := eachChild(entry, func(id uint32, v []byte) error {
			switch id {
			case idTrackNumber:
				t.Number = readUint(v)
			case idTrackUID:
				t.UID = readUint(v)
			case idTrackType:
				typ = readUint(v)
			case idFlagDefault:
				t.Default = readUint(v) != 0
			case idFlagForced:
				t.Forced = readUint(v) != 0
			case idCodecID:
				t.CodecID = readString(v)
			case idCodecPrivate:
				t.CodecPrivate = append([]byte(nil), v...)
			case idLanguage:
				t.Language = readString(v)
			case idLanguageBCP47:
				t.LanguageIETF = readString(v)
			case idName:
				t.Name = readString(v)
			case idDefaultDuration:
				meta.defaultDuration = time.Duration(readUint(v))
			case idContentEncodings:
				encs, err := parseContentEncodings(v)
				if err != nil {
					return err
				}
				meta.encodings = encs
			}
			return nil
		})
		if err != nil {
			return err
		}
		if typ != trackTypeSubtitle || t.Number == 0 {
			return nil
		}
		if len(t.CodecPrivate) > 0 {
			if cp, err := decodeAll(meta.encodings, 2, t.CodecPrivate); err == nil {
				t.CodecPrivate = cp
			}
		}
		t.CodecPrivate = bytes.TrimRight(t.CodecPrivate, "\x00")
		meta.codec = strings.ToUpper(t.CodecID)
		meta.header = string(t.CodecPrivate)
		h.Tracks = append(h.Tracks, t)
		h.meta[t.Number] = meta
		return nil
	})
}

func parseContentEncodings(data []byte) ([]contentEncoding, error) {
	var encs []contentEncoding
	err := eachChild(data, func(id uint32, v []byte) error {
		if id != idContentEncoding {
			return nil
		}
		e := contentEncoding{scope: 1}
		return func() error {
			err := eachChild(v, func(id uint32, w []byte) error {
				switch id {
				case idContentEncodingOrder:
					e.order = readUint(w)
				case idContentEncodingScope:
					e.scope = readUint(w)
				case idContentEncodingType:
					e.typ = readUint(w)
				case idContentEncryption:
					e.typ = 1
				case idContentCompression:
					return eachChild(w, func(id uint32, c []byte) error {
						switch id {
						case idContentCompAlgo:
							e.algo = readUint(c)
						case idContentCompSettings:
							e.settings = append([]byte(nil), c...)
						}
						return nil
					})
				}
				return nil
			})
			if err != nil {
				return err
			}
			encs = append(encs, e)
			return nil
		}()
	})
	// Decoding goes from the highest order to the lowest (the spec's order is the encoding order).
	sort.SliceStable(encs, func(i, j int) bool { return encs[i].order > encs[j].order })
	return encs, err
}

func parseChapters(data []byte) ([]Chapter, error) {
	var chapters []Chapter
	found := false
	err := eachChild(data, func(id uint32, edition []byte) error {
		if id != idEditionEntry || found {
			return nil
		}
		found = true
		chapters = []Chapter{}
		return eachChild(edition, func(id uint32, atom []byte) error {
			if id != idChapterAtom {
				return nil
			}
			var c Chapter
			hidden, enabled := false, true
			err := eachChild(atom, func(id uint32, v []byte) error {
				switch id {
				case idChapterTimeStart:
					c.Start = time.Duration(readUint(v))
				case idChapterTimeEnd:
					c.End = time.Duration(readUint(v))
				case idChapterFlagHidden:
					hidden = readUint(v) != 0
				case idChapterEnabled:
					enabled = readUint(v) != 0
				case idChapterDisplay:
					if c.Title != "" {
						return nil
					}
					return eachChild(v, func(id uint32, s []byte) error {
						if id == idChapString && c.Title == "" {
							c.Title = readString(s)
						}
						return nil
					})
				}
				return nil
			})
			if err != nil {
				return err
			}
			if !hidden && enabled {
				chapters = append(chapters, c)
			}
			return nil
		})
	})
	return chapters, err
}

// fillChapterEnds gives chapters without an end the next chapter's start (the last one the
// file's duration).
func fillChapterEnds(chapters []Chapter, duration time.Duration) {
	for i := range chapters {
		if chapters[i].End > chapters[i].Start {
			continue
		}
		if i+1 < len(chapters) && chapters[i+1].Start > chapters[i].Start {
			chapters[i].End = chapters[i+1].Start
		} else if duration > chapters[i].Start {
			chapters[i].End = duration
		}
	}
}

// readElement reads the whole element at an absolute position (bounded by limit) and returns
// its ID and data.
func (x *Extractor) readElement(ctx context.Context, f *fetcher, pos, limit int64) (uint32, []byte, error) {
	first := int64(64 << 10)
	if first > x.maxRead {
		first = x.maxRead
	}
	b, err := f.read(ctx, pos, first)
	if err != nil {
		return 0, nil, err
	}
	e, err := readHeader(b)
	if err != nil || e.size == unknownSize {
		return 0, nil, fmt.Errorf("%w: element header at %d", ErrCorrupt, pos)
	}
	total := e.total()
	if total > limit {
		return 0, nil, fmt.Errorf("%w: element 0x%X of %d bytes is too large", ErrCorrupt, e.id, total)
	}
	if total <= int64(len(b)) {
		return e.id, b[e.hlen:total], nil
	}
	out := make([]byte, len(b), total)
	copy(out, b)
	for int64(len(out)) < total {
		n := total - int64(len(out))
		if n > x.maxRead {
			n = x.maxRead
		}
		chunk, err := f.read(ctx, pos+int64(len(out)), n)
		if err != nil {
			return 0, nil, err
		}
		if len(chunk) == 0 {
			return 0, nil, fmt.Errorf("%w: element 0x%X is truncated", ErrCorrupt, e.id)
		}
		out = append(out, chunk...)
	}
	return e.id, out[e.hlen:], nil
}
