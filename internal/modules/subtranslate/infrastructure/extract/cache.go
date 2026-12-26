package extract

import (
	"context"
	"fmt"
)

// maxBlockElement caps a subtitle block element (ASS drawings can be large, never this large).
const maxBlockElement = 16 << 20

// rangeCache serves the reads of the cue strategy: the planned (merged) ranges are fetched
// whole the first time something inside them is needed; anything outside the plan is read on
// its own. Chunks behind the current position are dropped (cues are walked in file order).
type rangeCache struct {
	f        *fetcher
	plan     []span // sorted, not fetched yet
	chunks   []cachedChunk
	minAdHoc int64
}

type cachedChunk struct {
	off  int64
	data []byte
	eof  bool // shorter than asked: the file ends here
}

func newRangeCache(f *fetcher, plan []span) *rangeCache {
	return &rangeCache{f: f, plan: plan, minAdHoc: blockGuess}
}

// evictBefore drops chunks that end at or before off.
func (c *rangeCache) evictBefore(off int64) {
	kept := c.chunks[:0]
	for _, ch := range c.chunks {
		if ch.off+int64(len(ch.data)) > off {
			kept = append(kept, ch)
		}
	}
	for i := len(kept); i < len(c.chunks); i++ {
		c.chunks[i] = cachedChunk{}
	}
	c.chunks = kept
}

// lookup returns the cached bytes [off, off+n) (shorter if the file ends first).
func (c *rangeCache) lookup(off, n int64) ([]byte, bool) {
	for _, ch := range c.chunks {
		end := ch.off + int64(len(ch.data))
		if off < ch.off || off > end {
			continue
		}
		if off+n <= end {
			return ch.data[off-ch.off : off-ch.off+n], true
		}
		if ch.eof {
			return ch.data[off-ch.off:], true
		}
	}
	return nil, false
}

// get returns the bytes [off, off+n), reading them if needed (shorter only at end of file).
func (c *rangeCache) get(ctx context.Context, off, n int64) ([]byte, error) {
	if b, ok := c.lookup(off, n); ok {
		return b, nil
	}
	// A planned range that holds it.
	for i, sp := range c.plan {
		if sp.start <= off && off+n <= sp.end {
			c.plan = append(c.plan[:i:i], c.plan[i+1:]...)
			if err := c.fetch(ctx, sp.start, sp.end-sp.start); err != nil {
				return nil, err
			}
			if b, ok := c.lookup(off, n); ok {
				return b, nil
			}
			break
		}
	}
	size := n
	if size < c.minAdHoc {
		size = c.minAdHoc
	}
	if err := c.fetch(ctx, off, size); err != nil {
		return nil, err
	}
	if b, ok := c.lookup(off, n); ok {
		return b, nil
	}
	return nil, fmt.Errorf("%w: read past the end of the file", ErrCorrupt)
}

func (c *rangeCache) fetch(ctx context.Context, off, n int64) error {
	data, err := c.f.read(ctx, off, n)
	if err != nil {
		return err
	}
	c.chunks = append(c.chunks, cachedChunk{off: off, data: data, eof: int64(len(data)) < n})
	return nil
}

// element returns the ID and data of the element at off.
func (c *rangeCache) element(ctx context.Context, off int64) (uint32, []byte, error) {
	b, err := c.get(ctx, off, maxHeaderLen)
	if err != nil {
		return 0, nil, err
	}
	h, err := readHeader(b)
	if err != nil || h.size == unknownSize {
		return 0, nil, fmt.Errorf("%w: element header", ErrCorrupt)
	}
	if h.total() > maxBlockElement {
		return 0, nil, fmt.Errorf("%w: element of %d bytes", ErrCorrupt, h.total())
	}
	full, err := c.get(ctx, off, h.total())
	if err != nil {
		return 0, nil, err
	}
	if int64(len(full)) < h.total() {
		return 0, nil, fmt.Errorf("%w: truncated element", ErrCorrupt)
	}
	return h.id, full[h.hlen:], nil
}
