package extract

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"time"

	"seanime/internal/modules/subtranslate/domain"
)

// A minimal Matroska writer for the tests: EBML header, Segment with SeekHead, Info, Tracks
// (one video, one ASS and one SRT track), Chapters, clusters of 5 s with BlockGroups for the
// subtitles and a SimpleBlock video frame, and Cues.

const (
	tVideo = 1
	tASS   = 2
	tSRT   = 3

	clusterMs = 5000
)

type mkvOpts struct {
	clusters           int    // default 48
	videoFrame         int    // bytes of the video frame of each cluster, default 512 KiB
	noSubCues          bool   // cues only for the video track
	noRelPos           bool   // subtitle cues without CueRelativePosition
	unknownClusterSize bool   // clusters with unknown size
	srtStrip           []byte // header stripping (ContentCompAlgo 3) of the SRT track
	assZlib            bool   // zlib (ContentCompAlgo 0) on the ASS track
	padBeforeChapters  int    // a Void element of this size between Tracks and Chapters
	noCues             bool   // no Cues element at all
}

type mkvFile struct {
	data []byte
	ass  []domain.Line
	srt  []domain.Line
}

const assHeader = "[Script Info]\nScriptType: v4.00+\nPlayResX: 1920\nPlayResY: 1080\n\n" +
	"[V4+ Styles]\nFormat: Name, Fontname, Fontsize\nStyle: Default,Arial,60\nStyle: Sign,Arial,40\n\n" +
	"[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"

func ebmlID(id uint32) []byte {
	switch {
	case id >= 1<<24:
		return []byte{byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id)}
	case id >= 1<<16:
		return []byte{byte(id >> 16), byte(id >> 8), byte(id)}
	case id >= 1<<8:
		return []byte{byte(id >> 8), byte(id)}
	}
	return []byte{byte(id)}
}

func ebmlSize(n int) []byte {
	for l := 1; l <= 8; l++ {
		if uint64(n) < (uint64(1)<<(7*l))-1 {
			b := make([]byte, l)
			v := uint64(n) | uint64(1)<<(7*l)
			for i := l - 1; i >= 0; i-- {
				b[i] = byte(v)
				v >>= 8
			}
			return b
		}
	}
	panic("size too large")
}

// size8 is an 8-byte size field (as muxers write the Segment's).
func size8(n int) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, uint64(n)|uint64(1)<<56)
	return b
}

func el(id uint32, children ...[]byte) []byte {
	body := bytes.Join(children, nil)
	return append(append(ebmlID(id), ebmlSize(len(body))...), body...)
}

func uel(id uint32, v uint64) []byte {
	var b []byte
	for v > 0 {
		b = append([]byte{byte(v)}, b...)
		v >>= 8
	}
	if len(b) == 0 {
		b = []byte{0}
	}
	return el(id, b)
}

// uel8 is an unsigned element with a fixed 8-byte value (so its size doesn't depend on it).
func uel8(id uint32, v uint64) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, v)
	return el(id, b)
}

func fel(id uint32, v float64) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, math.Float64bits(v))
	return el(id, b)
}

func sel(id uint32, s string) []byte { return el(id, []byte(s)) }

func blockBody(track uint64, tc int16, flags byte, payload []byte) []byte {
	b := append(ebmlSize(int(track)), byte(uint16(tc)>>8), byte(uint16(tc)), flags)
	return append(b, payload...)
}

func zlibBytes(b []byte) []byte {
	var buf bytes.Buffer
	w := zlib.NewWriter(&buf)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

type cueEntry struct {
	time    uint64
	track   uint64
	cluster int
	rel     int // -1: none
	dur     uint64
}

func buildMKV(o mkvOpts) mkvFile {
	if o.clusters == 0 {
		o.clusters = 48
	}
	if o.videoFrame == 0 {
		o.videoFrame = 512 << 10
	}
	var out mkvFile

	info := el(idInfo, uel(idTimestampScale, 1_000_000), sel(0x4D80, "test"), fel(idDuration, float64(o.clusters*clusterMs)))

	assEnc := []byte(nil)
	if o.assZlib {
		assEnc = el(idContentEncodings, el(idContentEncoding, uel(idContentEncodingOrder, 0), uel(idContentEncodingScope, 1), uel(idContentEncodingType, 0),
			el(idContentCompression, uel(idContentCompAlgo, 0))))
	}
	srtEnc := []byte(nil)
	if o.srtStrip != nil {
		srtEnc = el(idContentEncodings, el(idContentEncoding, uel(idContentEncodingScope, 1),
			el(idContentCompression, uel(idContentCompAlgo, 3), el(idContentCompSettings, o.srtStrip))))
	}
	tracks := el(idTracks,
		el(idTrackEntry, uel(idTrackNumber, tVideo), uel(idTrackUID, 0x1111), uel(idTrackType, 1), sel(idCodecID, "V_MPEG4/ISO/AVC")),
		el(idTrackEntry, uel(idTrackNumber, tASS), uel(idTrackUID, 0xA55A55), uel(idTrackType, trackTypeSubtitle),
			sel(idCodecID, "S_TEXT/ASS"), el(idCodecPrivate, append([]byte(assHeader), 0)),
			sel(idLanguage, "spa"), sel(idLanguageBCP47, "es-419"), sel(idName, "Full, Signs"), assEnc),
		el(idTrackEntry, uel(idTrackNumber, tSRT), uel(idTrackUID, 0x5E7), uel(idTrackType, trackTypeSubtitle),
			sel(idCodecID, "S_TEXT/UTF8"), uel(idFlagDefault, 0), uel(idFlagForced, 1), sel(idName, "English Forced"), srtEnc),
	)
	chapters := el(idChapters, el(idEditionEntry,
		el(idChapterAtom, uel(0x73C4, 1), uel(idChapterTimeStart, 0), uel(idChapterTimeEnd, uint64(90*time.Second)),
			el(idChapterDisplay, sel(idChapString, "Opening"), sel(0x437C, "eng"))),
		el(idChapterAtom, uel(0x73C4, 2), uel(idChapterTimeStart, uint64(90*time.Second)),
			el(idChapterDisplay, sel(idChapString, "Part A"))),
		el(idChapterAtom, uel(0x73C4, 3), uel(idChapterTimeStart, uint64(100*time.Second)), uel(idChapterFlagHidden, 1),
			el(idChapterDisplay, sel(idChapString, "Hidden"))),
	))
	var pad []byte
	if o.padBeforeChapters > 0 {
		pad = el(idVoid, make([]byte, o.padBeforeChapters))
	}

	// Clusters.
	var clusters []byte
	var cues []cueEntry
	readOrder := 0
	for i := 0; i < o.clusters; i++ {
		ts := uint64(i * clusterMs)
		var children [][]byte
		children = append(children, uel(idTimestamp, ts))
		video := el(idSimpleBlock, blockBody(tVideo, 0, 0x80, make([]byte, o.videoFrame)))
		type sub struct {
			track uint64
			tc    int16
			dur   uint64
			elem  []byte
		}
		var subs []sub

		srtText := fmt.Sprintf("- Línea %d\nsegunda", i)
		out.srt = append(out.srt, domain.Line{ReadOrder: i, Start: ms(int(ts) + 500), End: ms(int(ts) + 4500), Text: srtText})
		srtPayload := []byte(srtText)
		if o.srtStrip != nil {
			srtPayload = bytes.TrimPrefix(srtPayload, o.srtStrip)
		}
		subs = append(subs, sub{tSRT, 500, 4000, el(idBlockGroup, el(idBlock, blockBody(tSRT, 500, 0, srtPayload)), uel(idBlockDuration, 4000))})

		for _, ev := range []struct {
			tc     int16
			dur    uint64
			layer  int
			style  string
			name   string
			mv     int
			effect string
			text   string
		}{
			{1000, 2000, 0, "Default", "Ana", 10, "", fmt.Sprintf("Hola, mundo %d, {\\i1}qué tal{\\i0}", i)},
			{3000, 1500, 1, "Sign", "", 0, "", fmt.Sprintf("Cartel %d", i)},
		} {
			payload := fmt.Sprintf("%d,%d,%s,%s,0,0,%d,%s,%s", readOrder, ev.layer, ev.style, ev.name, ev.mv, ev.effect, ev.text)
			out.ass = append(out.ass, domain.Line{ReadOrder: readOrder, Start: ms(int(ts) + int(ev.tc)), End: ms(int(ts) + int(ev.tc) + int(ev.dur)),
				Layer: ev.layer, Style: ev.style, Name: ev.name, MarginV: ev.mv, Effect: ev.effect, Text: ev.text})
			readOrder++
			p := []byte(payload)
			if o.assZlib {
				p = zlibBytes(p)
			}
			subs = append(subs, sub{tASS, ev.tc, ev.dur, el(idBlockGroup, el(idBlock, blockBody(tASS, ev.tc, 0, p)), uel(idBlockDuration, ev.dur))})
		}

		// Even clusters: subtitles before the video frame; odd: after.
		rels := make([]int, len(subs))
		dataLen := len(children[0])
		if i%2 == 1 {
			children = append(children, video)
			dataLen += len(video)
		}
		for j, s := range subs {
			rels[j] = dataLen
			children = append(children, s.elem)
			dataLen += len(s.elem)
		}
		if i%2 == 0 {
			children = append(children, video)
		}
		body := bytes.Join(children, nil)
		var cl []byte
		if o.unknownClusterSize {
			cl = append(append(ebmlID(idCluster), 0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF), body...)
		} else {
			cl = append(append(ebmlID(idCluster), ebmlSize(len(body))...), body...)
		}
		cues = append(cues, cueEntry{time: ts, track: tVideo, cluster: len(clusters), rel: -1})
		if !o.noSubCues {
			for j, s := range subs {
				rel := rels[j]
				if o.noRelPos {
					rel = -1
				}
				cues = append(cues, cueEntry{time: uint64(int64(ts) + int64(s.tc)), track: s.track, cluster: len(clusters), rel: rel, dur: s.dur})
			}
		}
		clusters = append(clusters, cl...)
	}

	sort.SliceStable(cues, func(i, j int) bool { return cues[i].time < cues[j].time })

	// Layout: SeekHead | Info | Tracks | [Void] | Chapters | Clusters | Cues.
	seekHead := func(pInfo, pTracks, pChapters, pCues int) []byte {
		entry := func(id uint32, pos int) []byte {
			return el(idSeek, el(idSeekID, ebmlID(id)), uel8(idSeekPosition, uint64(pos)))
		}
		if o.noCues {
			return el(idSeekHead, entry(idInfo, pInfo), entry(idTracks, pTracks), entry(idChapters, pChapters))
		}
		return el(idSeekHead, entry(idInfo, pInfo), entry(idTracks, pTracks), entry(idChapters, pChapters), entry(idCues, pCues))
	}
	shLen := len(seekHead(0, 0, 0, 0))
	pInfo := shLen
	pTracks := pInfo + len(info)
	pChapters := pTracks + len(tracks) + len(pad)
	clusterBase := pChapters + len(chapters)
	pCues := clusterBase + len(clusters)

	var cuePoints [][]byte
	for _, c := range cues {
		tp := [][]byte{uel(idCueTrack, c.track), uel(idCueClusterPosition, uint64(clusterBase+c.cluster))}
		if c.rel >= 0 {
			tp = append(tp, uel(idCueRelativePosition, uint64(c.rel)))
		}
		if c.dur > 0 {
			tp = append(tp, uel(idCueDuration, c.dur))
		}
		cuePoints = append(cuePoints, el(idCuePoint, uel(idCueTime, c.time), el(idCueTrackPositions, tp...)))
	}
	cuesEl := el(idCues, cuePoints...)
	if o.noCues {
		cuesEl = nil
	}

	segBody := bytes.Join([][]byte{seekHead(pInfo, pTracks, pChapters, pCues), info, tracks, pad, chapters, clusters, cuesEl}, nil)
	ebmlHeader := el(idEBML, uel(0x4286, 1), uel(0x42F7, 1), uel(0x42F2, 4), uel(0x42F3, 8), sel(0x4282, "matroska"), uel(0x4287, 4), uel(0x4285, 2))
	out.data = bytes.Join([][]byte{ebmlHeader, ebmlID(idSegment), size8(len(segBody)), segBody}, nil)
	return out
}

func ms(n int) time.Duration { return time.Duration(n) * time.Millisecond }
