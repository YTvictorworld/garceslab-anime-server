package extract

import (
	"math"
	"sort"
)

const (
	// maxCuesElement caps the Cues element (a two-hour film with a cue per subtitle block
	// is well under 1 MiB).
	maxCuesElement = 64 << 20
	// clusterHeadGuess is how much of a cluster is read for its header and Timestamp.
	clusterHeadGuess = 64
	// blockGuess is how much is read for a subtitle block before knowing its size (more is
	// read when the block turns out to be larger).
	blockGuess = 4 << 10
)

// cuePoint is a cue of the wanted track.
type cuePoint struct {
	time    uint64 // CueTime, ticks
	cluster int64  // absolute offset of the cluster
	rel     int64  // CueRelativePosition (from the cluster data start), -1 if absent
	dur     int64  // CueDuration, ticks, -1 if absent
	ord     int    // index in time order (the ReadOrder of SRT/WebVTT lines)
}

// parseCues returns the cues of track and the smallest cluster position of any track
// (absolute, -1 if none), which is where a scan can start.
func parseCues(data []byte, segStart int64, track uint64) ([]cuePoint, int64, error) {
	var cues []cuePoint
	minCluster := int64(-1)
	err := eachChild(data, func(id uint32, point []byte) error {
		if id != idCuePoint {
			return nil
		}
		var t uint64
		var positions [][]byte
		err := eachChild(point, func(id uint32, v []byte) error {
			switch id {
			case idCueTime:
				t = readUint(v)
			case idCueTrackPositions:
				positions = append(positions, v)
			}
			return nil
		})
		if err != nil {
			return nil // a broken cue point is skipped
		}
		for _, tp := range positions {
			c := cuePoint{time: t, cluster: -1, rel: -1, dur: -1}
			var tr uint64
			err := eachChild(tp, func(id uint32, v []byte) error {
				switch id {
				case idCueTrack:
					tr = readUint(v)
				case idCueClusterPosition:
					if p := readUint(v); p < math.MaxInt64/2 {
						c.cluster = segStart + int64(p)
					}
				case idCueRelativePosition:
					if p := readUint(v); p < math.MaxInt64/2 {
						c.rel = int64(p)
					}
				case idCueDuration:
					if d := readUint(v); d < math.MaxInt64/2 {
						c.dur = int64(d)
					}
				}
				return nil
			})
			if err != nil || c.cluster < 0 {
				continue
			}
			if minCluster < 0 || c.cluster < minCluster {
				minCluster = c.cluster
			}
			if tr == track {
				cues = append(cues, c)
			}
		}
		return nil
	})
	if err != nil && len(cues) == 0 {
		return nil, minCluster, err
	}
	sortCuesByTime(cues)
	// One entry per block: muxers sometimes repeat a cue point.
	out := cues[:0]
	seen := map[[2]int64]bool{}
	for _, c := range cues {
		if c.rel >= 0 {
			k := [2]int64{c.cluster, c.rel}
			if seen[k] {
				continue
			}
			seen[k] = true
		}
		c.ord = len(out)
		out = append(out, c)
	}
	return out, minCluster, nil
}

func sortCuesByTime(cues []cuePoint) {
	sort.SliceStable(cues, func(i, j int) bool {
		a, b := cues[i], cues[j]
		if a.time != b.time {
			return a.time < b.time
		}
		if a.cluster != b.cluster {
			return a.cluster < b.cluster
		}
		return a.rel < b.rel
	})
}

func sortCuesByPosition(cues []cuePoint) {
	sort.SliceStable(cues, func(i, j int) bool {
		a, b := cues[i], cues[j]
		if a.cluster != b.cluster {
			return a.cluster < b.cluster
		}
		return a.rel < b.rel
	})
}

// span is a byte range [start, end) of the file.
type span struct{ start, end int64 }

// cueSpans are the byte ranges a cue with a relative position needs: the cluster header and
// the block (the cluster's size field is 1 to 8 bytes long, so the block range covers both).
func cueSpans(c cuePoint) []span {
	return []span{
		{c.cluster, c.cluster + clusterHeadGuess},
		{c.cluster + 4 + 1 + c.rel, c.cluster + 4 + 8 + c.rel + blockGuess},
	}
}

// mergeSpans sorts the ranges and joins those closer than gap, as long as a joined range
// stays within maxRead.
func mergeSpans(spans []span, gap, maxRead int64) []span {
	if len(spans) == 0 {
		return nil
	}
	s := append([]span(nil), spans...)
	sort.Slice(s, func(i, j int) bool { return s[i].start < s[j].start })
	out := []span{s[0]}
	for _, r := range s[1:] {
		last := &out[len(out)-1]
		if r.end <= last.end {
			continue
		}
		if r.start-last.end <= gap && r.end-last.start <= maxRead {
			last.end = r.end
			continue
		}
		out = append(out, r)
	}
	return out
}
