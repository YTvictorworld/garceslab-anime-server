package extract

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// groupPeek is how much of a BlockGroup is looked at to learn its track.
const groupPeek = 32

// stream reads the file sequentially from an offset in MaxRead chunks. buf always starts at
// the parse position (off). Skips beyond the buffer jump without downloading the skipped
// bytes (large video frames).
type stream struct {
	r     *run
	off   int64 // absolute offset of buf[0]
	buf   []byte
	eof   bool  // the server returned less than asked: the file ends
	limit int64 // absolute offset not to read past, -1 = none

	rated   bool // the scan's bandwidth cap applies
	t0      time.Time
	base    int64 // the run's bytes read when the scan started
	started bool
	read    int64
}

func (r *run) newStream(start int64, rated bool) *stream {
	return &stream{r: r, off: start, limit: r.h.segEnd, rated: rated}
}

// fill makes buf hold at least need bytes, unless the file (or the limit) ends first.
func (s *stream) fill(ctx context.Context, need int64) error {
	for int64(len(s.buf)) < need && !s.eof {
		next := s.off + int64(len(s.buf))
		n := s.r.x.maxRead
		if s.limit >= 0 {
			if next >= s.limit {
				return nil
			}
			if next+n > s.limit {
				n = s.limit - next
			}
		}
		if err := s.wait(ctx); err != nil {
			return err
		}
		chunk, err := s.r.f.read(ctx, next, n)
		if err != nil {
			return err
		}
		s.read += int64(len(chunk))
		if int64(len(chunk)) < n {
			s.eof = true
		}
		s.buf = append(s.buf, chunk...)
	}
	return nil
}

// wait keeps the scan under ScanBytesPerSec: the next read starts no earlier than the time
// the bytes read so far take at that rate.
func (s *stream) wait(ctx context.Context) error {
	if !s.rated {
		return nil
	}
	clock := s.r.x.clock
	now := clock.Now()
	// Every byte the run reads during the scan counts, not only the scan's own chunks: the small
	// reads in between (cluster heads, the top-level walk) must not let the scan go over the cap.
	if !s.started {
		s.started, s.t0, s.base = true, now, s.r.f.bytes
		return nil
	}
	due := s.t0.Add(time.Duration(float64(s.r.f.bytes-s.base) / float64(s.r.x.scanRate) * float64(time.Second)))
	if d := due.Sub(now); d > 0 {
		return clock.Sleep(ctx, d)
	}
	return nil
}

// consume moves past n buffered bytes.
func (s *stream) consume(n int64) {
	s.buf = s.buf[n:]
	s.off += n
	if len(s.buf) == 0 {
		s.buf = nil
	}
}

// skip moves past n bytes, jumping when they are not buffered.
func (s *stream) skip(n int64) {
	if n <= int64(len(s.buf)) {
		s.consume(n)
		return
	}
	s.off += n
	s.buf = nil
}

// header reads the element header at the position; ok is false at the end of the data.
func (s *stream) header(ctx context.Context) (elemHeader, bool, error) {
	if err := s.fill(ctx, maxHeaderLen); err != nil {
		return elemHeader{}, false, err
	}
	if len(s.buf) == 0 {
		return elemHeader{}, false, nil
	}
	h, err := readHeader(s.buf)
	if errors.Is(err, errShort) {
		return elemHeader{}, false, nil // the file ends inside a header
	}
	if err != nil {
		return elemHeader{}, false, fmt.Errorf("%w: element header at %d", ErrCorrupt, s.off)
	}
	return h, true, nil
}

// scan parses clusters from the stream position: the whole segment, or only the cluster
// there (oneCluster, for cues without a relative position).
func (r *run) scan(ctx context.Context, s *stream, oneCluster bool) error {
	if oneCluster {
		s.limit = s.off + clusterHeadGuess
		if r.h.segEnd >= 0 && s.limit > r.h.segEnd {
			s.limit = r.h.segEnd
		}
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.h.segEnd >= 0 && s.off >= r.h.segEnd {
			return nil
		}
		h, ok, err := s.header(ctx)
		if err != nil || !ok {
			return err
		}
		if h.id != idCluster {
			if oneCluster {
				return fmt.Errorf("%w: no cluster at the cue position", ErrCorrupt)
			}
			if h.size == unknownSize {
				return nil // nothing after can be found without its size
			}
			s.skip(h.total())
			continue
		}
		pos := s.off
		s.consume(int64(h.hlen))
		end := int64(-1)
		if h.size != unknownSize {
			end = s.off + h.size
		}
		if oneCluster {
			s.limit = r.h.segEnd
			if end >= 0 && (s.limit < 0 || end < s.limit) {
				s.limit = end
			}
		}
		if err := r.scanCluster(ctx, s, pos, end); err != nil {
			return err
		}
		if oneCluster {
			return nil
		}
		if end >= 0 && s.off != end {
			s.skip(end - s.off)
		}
	}
}

// scanCluster parses the children of the cluster at pos (data end: end, -1 if unknown size,
// then the cluster ends where a top-level element starts).
func (r *run) scanCluster(ctx context.Context, s *stream, pos, end int64) error {
	ts := int64(-1)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if end >= 0 && s.off >= end {
			return nil
		}
		h, ok, err := s.header(ctx)
		if err != nil || !ok {
			return err
		}
		if end < 0 && isTopLevel(h.id) {
			return nil
		}
		if h.size == unknownSize {
			return fmt.Errorf("%w: unknown-size element 0x%X in a cluster", ErrCorrupt, h.id)
		}
		total := h.total()
		if end >= 0 && s.off+total > end {
			return fmt.Errorf("%w: element 0x%X overruns its cluster", ErrCorrupt, h.id)
		}
		abs := s.off
		switch h.id {
		case idTimestamp:
			if err := s.fill(ctx, total); err != nil {
				return err
			}
			if int64(len(s.buf)) < total {
				return nil
			}
			ts = int64(readUint(s.buf[h.hlen:total]))
		case idSimpleBlock, idBlockGroup:
			mine, err := r.peekTrack(ctx, s, h)
			if err != nil {
				return err
			}
			if !mine || r.done[abs] || total > maxBlockElement {
				break
			}
			if ts < 0 {
				r.warnOnce("block before the cluster timestamp skipped", nil)
				break
			}
			if err := s.fill(ctx, total); err != nil {
				return err
			}
			if int64(len(s.buf)) < total {
				return nil // truncated file
			}
			blk, err := parseBlockElement(h.id, s.buf[h.hlen:total])
			if err != nil {
				r.warnOnce("subtitle block not readable", err)
				break
			}
			if blk.track == r.track {
				r.addBlock(abs, pos, ts, blk, -1, -1)
			}
		}
		s.skip(total)
	}
}

// peekTrack tells whether the block element at the position belongs to the track, reading
// only its first bytes.
func (r *run) peekTrack(ctx context.Context, s *stream, h elemHeader) (bool, error) {
	n := int64(h.hlen) + groupPeek
	if n > h.total() {
		n = h.total()
	}
	if err := s.fill(ctx, n); err != nil {
		return false, err
	}
	if int64(len(s.buf)) < n {
		return false, nil
	}
	body := s.buf[h.hlen:n]
	var tn uint64
	var ok bool
	if h.id == idSimpleBlock {
		tn, ok = blockTrack(body)
	} else {
		tn, ok = groupTrack(body)
		if !ok && h.total() <= maxBlockElement {
			// The Block is not among the first bytes: look at the whole group.
			if err := s.fill(ctx, h.total()); err != nil {
				return false, err
			}
			if int64(len(s.buf)) < h.total() {
				return false, nil
			}
			tn, ok = groupTrack(s.buf[h.hlen:h.total()])
		}
	}
	return ok && tn == r.track, nil
}
