package extract

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"seanime/internal/modules/subtranslate/domain"
)

const (
	// focusBefore and focusAfter bound the first pass around the focus time.
	focusBefore = 30 * time.Second
	focusAfter  = 5 * time.Minute
)

// run is the state of one Extract call.
type run struct {
	x      *Extractor
	h      *Header
	track  uint64
	meta   trackMeta
	emit   func([]domain.Line) error
	f      *fetcher
	logged bool

	pending []domain.Line
	emitted int

	done        map[int64]bool    // absolute offsets of the blocks already turned into lines
	doneCue     map[[2]int64]bool // (cluster, rel) of cues already handled
	doneCluster map[int64]bool    // clusters read whole (cues without a relative position)
	clusterTS   map[int64]clusterHead
	cueAt       map[[2]int64]cuePoint // (cluster, time) → cue, for blocks of whole clusters
	seq         int                   // ReadOrder of SRT/WebVTT lines found without a cue
}

type clusterHead struct {
	ts        int64 // cluster Timestamp, ticks
	dataStart int64 // absolute offset of the cluster data
}

// Extract emits the events of subtitle track number in batches via emit (called from this
// goroutine; each batch is in time order). With focus >= 0 the cue blocks with a time in
// [focus-30s, focus+5min] come first, then the rest from the beginning (so batches may come
// out of global order); no block is emitted twice. It returns when everything is emitted,
// with ErrNoCues if the track has no cue points and the scan fallback is off.
//
// An event's End is Start + BlockDuration; without it, Start + CueDuration; without both,
// Start + the track's DefaultDuration; and when the file says nothing, End == Start (a
// zero-length event the caller can recognise and time itself).
//
// SRT/WebVTT lines get as ReadOrder their index among the track's cue points in time order
// (scan: their index in file order).
func (x *Extractor) Extract(ctx context.Context, link Link, h *Header, number uint64, focus time.Duration, emit func([]domain.Line) error) error {
	if h == nil {
		return errors.New("extract: nil header")
	}
	meta, ok := h.meta[number]
	if !ok {
		return ErrTrackNotFound
	}
	if !domain.IsTextCodec(meta.codec) {
		return ErrUnsupportedCodec
	}
	if err := checkEncodings(meta.encodings); err != nil {
		return err
	}
	r := &run{
		x: x, h: h, track: number, meta: meta, emit: emit,
		f:           x.newFetcher(link),
		done:        map[int64]bool{},
		doneCue:     map[[2]int64]bool{},
		doneCluster: map[int64]bool{},
		clusterTS:   map[int64]clusterHead{},
		cueAt:       map[[2]int64]cuePoint{},
	}
	r.f.beforeRequest = r.flush
	defer r.f.close()

	err := r.extract(ctx, focus)
	if err == nil {
		err = r.flush()
	}
	ev := x.log.Debug()
	if err != nil {
		ev = x.log.Warn().Str("error", errorClass(err))
	}
	ev.Uint64("track", number).Int("requests", r.f.requests).Int64("bytes", r.f.bytes).Int("lines", r.emitted).Msg("subtitle extraction finished")
	return err
}

// errorClass is a loggable description of an error (ours never carry URLs).
func errorClass(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	}
	return err.Error()
}

func (r *run) extract(ctx context.Context, focus time.Duration) error {
	var cues []cuePoint
	minCluster := int64(-1)
	if r.h.cuesPos >= 0 {
		id, data, err := r.x.readElement(ctx, r.f, r.h.cuesPos, maxCuesElement)
		switch {
		case err != nil && !errors.Is(err, ErrCorrupt):
			return err
		case err != nil:
			r.x.log.Debug().Str("error", err.Error()).Msg("cues not readable")
		case id != idCues:
			r.x.log.Debug().Msg("seek head points to something that is not Cues")
		default:
			cues, minCluster, err = parseCues(data, r.h.segStart, r.track)
			if err != nil {
				r.x.log.Debug().Str("error", err.Error()).Msg("cues not readable")
			}
		}
	}
	if len(cues) == 0 {
		if !r.x.allowScan {
			return ErrNoCues
		}
		start := r.h.firstCluster
		if start < 0 {
			start = minCluster
		}
		if start < 0 {
			var err error
			if start, err = r.findFirstCluster(ctx); err != nil {
				return err
			}
		}
		s := r.newStream(start, true)
		return r.scan(ctx, s, false)
	}
	r.seq = len(cues)
	for _, c := range cues {
		if c.rel < 0 {
			r.cueAt[[2]int64{c.cluster, int64(c.time)}] = c
		}
	}
	if focus >= 0 {
		lo := r.ticks(focus - focusBefore)
		hi := r.ticks(focus + focusAfter)
		var first []cuePoint
		for _, c := range cues {
			if int64(c.time) >= lo && int64(c.time) <= hi {
				first = append(first, c)
			}
		}
		if err := r.phase(ctx, first); err != nil {
			return err
		}
		if err := r.flush(); err != nil {
			return err
		}
	}
	return r.phase(ctx, cues)
}

// ticks converts a duration into timestamp ticks (rounded down; negative stays negative).
func (r *run) ticks(d time.Duration) int64 {
	return int64(d) / r.h.scale
}

// phase handles a set of cues in file order, reading merged ranges.
func (r *run) phase(ctx context.Context, cues []cuePoint) error {
	todo := make([]cuePoint, 0, len(cues))
	for _, c := range cues {
		if !r.doneCue[[2]int64{c.cluster, c.rel}] {
			todo = append(todo, c)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	sortCuesByPosition(todo)
	var spans []span
	for _, c := range todo {
		if c.rel >= 0 {
			if _, ok := r.clusterTS[c.cluster]; ok {
				spans = append(spans, cueSpans(c)[1])
			} else {
				spans = append(spans, cueSpans(c)...)
			}
		}
	}
	cache := newRangeCache(r.f, mergeSpans(spans, r.x.mergeGap, r.x.maxRead))
	for _, c := range todo {
		if err := ctx.Err(); err != nil {
			return err
		}
		cache.evictBefore(c.cluster)
		key := [2]int64{c.cluster, c.rel}
		if c.rel < 0 {
			if !r.doneCluster[c.cluster] {
				r.doneCluster[c.cluster] = true
				s := r.newStream(c.cluster, false)
				if err := r.scan(ctx, s, true); err != nil {
					if fatalRead(ctx, err) {
						return err
					}
					r.warnOnce("cluster not readable", err)
				}
			}
			r.doneCue[key] = true
			continue
		}
		if err := r.cueBlock(ctx, cache, c); err != nil {
			if fatalRead(ctx, err) {
				return err
			}
			r.warnOnce("cue block not readable", err)
		}
		r.doneCue[key] = true
	}
	return nil
}

// cueBlock reads and emits the block a cue points to.
func (r *run) cueBlock(ctx context.Context, cache *rangeCache, c cuePoint) error {
	ch, err := r.clusterHeader(ctx, cache, c.cluster)
	if err != nil {
		return err
	}
	abs := ch.dataStart + c.rel
	if r.done[abs] {
		return nil
	}
	id, data, err := cache.element(ctx, abs)
	if err != nil {
		return err
	}
	blk, err := parseBlockElement(id, data)
	if err != nil {
		return err
	}
	if blk.track != r.track {
		return fmt.Errorf("%w: cue points to a block of another track", ErrCorrupt)
	}
	r.addBlock(abs, c.cluster, ch.ts, blk, c.dur, c.ord)
	return nil
}

// clusterHeader reads a cluster's header and Timestamp (cached per cluster).
func (r *run) clusterHeader(ctx context.Context, cache *rangeCache, pos int64) (clusterHead, error) {
	if ch, ok := r.clusterTS[pos]; ok {
		return ch, nil
	}
	for _, n := range []int64{clusterHeadGuess, 4 << 10} {
		b, err := cache.get(ctx, pos, n)
		if err != nil {
			return clusterHead{}, err
		}
		ch, err := parseClusterHead(b, pos)
		if errors.Is(err, errShort) && int64(len(b)) == n {
			continue
		}
		if err != nil {
			return clusterHead{}, err
		}
		r.clusterTS[pos] = ch
		return ch, nil
	}
	return clusterHead{}, fmt.Errorf("%w: no cluster timestamp near the cluster start", ErrCorrupt)
}

// parseClusterHead reads the Cluster header and its Timestamp from the first bytes of a
// cluster (errShort: read more).
func parseClusterHead(b []byte, pos int64) (clusterHead, error) {
	h, err := readHeader(b)
	if err == errShort {
		return clusterHead{}, errShort
	}
	if err != nil || h.id != idCluster {
		return clusterHead{}, fmt.Errorf("%w: no cluster at the cue position", ErrCorrupt)
	}
	p := h.hlen
	for {
		if h.size != unknownSize && int64(p-h.hlen) >= h.size {
			return clusterHead{}, fmt.Errorf("%w: cluster without a timestamp", ErrCorrupt)
		}
		e, err := readHeader(b[p:])
		if err == errShort {
			return clusterHead{}, errShort
		}
		if err != nil || e.size == unknownSize {
			return clusterHead{}, fmt.Errorf("%w: cluster child", ErrCorrupt)
		}
		if int64(len(b)-p) < e.total() {
			return clusterHead{}, errShort
		}
		if e.id == idTimestamp {
			v := readUint(b[p+e.hlen : p+int(e.total())])
			return clusterHead{ts: int64(v), dataStart: pos + int64(h.hlen)}, nil
		}
		switch e.id {
		case idCRC32, idVoid, 0xA7 /* Position */, 0xAB /* PrevSize */, 0x5854 /* SilentTracks */ :
			p += int(e.total())
		default:
			return clusterHead{}, fmt.Errorf("%w: cluster timestamp is not before its blocks", ErrCorrupt)
		}
	}
}

// addBlock turns a block of the track into a pending line (once per block).
// ord < 0 means "no cue at hand": the cue of the same cluster and time gives it (and the
// CueDuration), else the next number after the cues.
func (r *run) addBlock(abs, clusterPos, clusterTS int64, blk block, cueDur int64, ord int) {
	if r.done[abs] {
		return
	}
	r.done[abs] = true
	if blk.laced {
		r.warnOnce("laced subtitle block skipped", nil)
		return
	}
	payload, err := decodeAll(r.meta.encodings, 1, blk.payload)
	if err != nil {
		r.warnOnce("subtitle block not decodable", err)
		return
	}
	startTicks := clusterTS + int64(blk.timecode)
	if startTicks < 0 {
		startTicks = 0
	}
	start := time.Duration(startTicks * r.h.scale)
	if ord < 0 {
		if c, ok := r.cueAt[[2]int64{clusterPos, startTicks}]; ok {
			ord = c.ord
			if cueDur < 0 {
				cueDur = c.dur
			}
		} else {
			ord = r.seq
			r.seq++
		}
	}
	var dur time.Duration
	switch {
	case blk.duration >= 0:
		dur = time.Duration(blk.duration * r.h.scale)
	case cueDur >= 0:
		dur = time.Duration(cueDur * r.h.scale)
	default:
		dur = r.meta.defaultDuration
	}
	r.pending = append(r.pending, makeLine(r.meta.codec, payload, start, start+dur, ord))
}

// flush emits the pending lines as one batch in time order.
func (r *run) flush() error {
	if len(r.pending) == 0 {
		return nil
	}
	batch := r.pending
	r.pending = nil
	sort.SliceStable(batch, func(i, j int) bool {
		if batch[i].Start != batch[j].Start {
			return batch[i].Start < batch[j].Start
		}
		return batch[i].ReadOrder < batch[j].ReadOrder
	})
	r.emitted += len(batch)
	if err := r.emit(batch); err != nil {
		return emitError{err}
	}
	return nil
}

// warnOnce logs the first problem of a kind per call (no text, no URL).
func (r *run) warnOnce(msg string, err error) {
	if r.logged {
		return
	}
	r.logged = true
	ev := r.x.log.Warn().Uint64("track", r.track)
	if err != nil {
		ev = ev.Str("error", err.Error())
	}
	ev.Msg(msg)
}

// findFirstCluster walks the top-level elements from the end of the first header read
// (large attachments may push the clusters past it) with small header reads.
func (r *run) findFirstCluster(ctx context.Context) (int64, error) {
	pos := r.h.walkFrom
	for i := 0; pos >= 0 && i < 256; i++ {
		if r.h.segEnd >= 0 && pos >= r.h.segEnd {
			break
		}
		b, err := r.f.read(ctx, pos, maxHeaderLen)
		if err != nil {
			return 0, err
		}
		e, err := readHeader(b)
		if err != nil {
			break
		}
		if e.id == idCluster {
			return pos, nil
		}
		if e.size == unknownSize {
			break
		}
		pos += e.total()
	}
	return 0, fmt.Errorf("%w: no cluster found", ErrCorrupt)
}

// fatalRead reports whether an error at one cue stops the whole reading: the context ended, or
// the file can't be fetched any more (the link refused, the server ignores ranges, an unexpected
// HTTP status). Anything else about one block (a malformed or unexpected element, a short or odd
// block) only loses that line: the reading goes on, so one bad block can't leave the rest of the
// episode untranslated.
func fatalRead(ctx context.Context, err error) bool {
	var ee emitError
	return errors.As(err, &ee) || ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, ErrLinkRejected) || errors.Is(err, ErrNoRange) || errors.Is(err, ErrHTTPStatus)
}

// emitError is the caller's own error from emit: it always stops the reading.
type emitError struct{ err error }

func (e emitError) Error() string { return e.err.Error() }
func (e emitError) Unwrap() error { return e.err }
