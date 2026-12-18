package cassette

import (
	"context"
	"sync"
)

// SegmentTable tracks which segments are ready
type SegmentTable struct {
	mu       sync.RWMutex
	segments []segmentEntry
}

type segmentEntry struct {
	// ch is closed when the segment is ready on disk.
	ch chan struct{}
	// encoderID is the head that produced the segment (-1: another pipeline's, reused).
	encoderID int
	// path is the file it is served from.
	path string
}

// NewSegmentTable creates a table with initialLen segments
func NewSegmentTable(initialLen int32) *SegmentTable {
	st := &SegmentTable{
		segments: make([]segmentEntry, initialLen, max(initialLen, 2048)),
	}
	for i := range st.segments {
		st.segments[i].ch = make(chan struct{})
	}
	return st
}

// Grow extends the table to at least newLen segments
func (st *SegmentTable) Grow(newLen int) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if newLen <= len(st.segments) {
		return
	}
	for i := len(st.segments); i < newLen; i++ {
		st.segments = append(st.segments, segmentEntry{ch: make(chan struct{})})
	}
}

// Len returns the current number of tracked segments
func (st *SegmentTable) Len() int {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return len(st.segments)
}

// IsReady returns true if segment is ready
func (st *SegmentTable) IsReady(seg int32) bool {
	st.mu.RLock()
	ch := st.segments[seg].ch
	st.mu.RUnlock()
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// isReadyLocked is like IsReady but expects at least an RLock to be held.
func (st *SegmentTable) isReadyLocked(seg int32) bool {
	select {
	case <-st.segments[seg].ch:
		return true
	default:
		return false
	}
}

// MarkReady marks a segment as ready, served from path. It reports whether this call marked it
// (false: it was already ready).
func (st *SegmentTable) MarkReady(seg int32, encoderID int, path string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	select {
	case <-st.segments[seg].ch:
		return false // Already closed — idempotent.
	default:
		st.segments[seg].encoderID = encoderID
		st.segments[seg].path = path
		close(st.segments[seg].ch)
		return true
	}
}

// Path returns the file a ready segment is served from.
func (st *SegmentTable) Path(seg int32) string {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.segments[seg].path
}

// EncoderID returns the encoder that produced the given segment
func (st *SegmentTable) EncoderID(seg int32) int {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.segments[seg].encoderID
}

// WaitFor blocks until segment is ready or context is cancelled
func (st *SegmentTable) WaitFor(ctx context.Context, seg int32, kill <-chan struct{}) error {
	st.mu.RLock()
	ch := st.segments[seg].ch
	st.mu.RUnlock()

	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-kill:
		return context.Canceled
	}
}
