package cassette

import (
	"container/list"
	"os"
	"sync"
)

// Disk caps for the segments (plan #100, §3.5 point 7). Segments live on the server's /tmp tmpfs
// (8 GB), which they share with the direct stream reader's file cache (about 1.2 GB an episode),
// and a copy path holds about twice its episode (the cached file and its segments). So the
// segments get a cap per session and a cap for all sessions; past either, the oldest finished
// segments are removed first, never the one being played nor the next three, nor one an ffmpeg
// has just listed (its head is still "at" it, and a request would wait for that head). A removed segment is
// made again if the player asks for it (a seek back). The caps are checked as each segment is
// finished (ffmpeg writes it, then lists it), so a session can pass its cap by the segments its
// ffmpeg is writing at that moment.

const (
	// DefaultSessionDiskCap is the most bytes of segments one session keeps.
	DefaultSessionDiskCap int64 = 1536 << 20 // 1.5 GiB
	// DefaultTotalDiskCap is the most bytes of segments all sessions keep.
	DefaultTotalDiskCap int64 = 4 << 30
	// protectedAhead is how many segments after the one being played are never removed.
	protectedAhead = 3
)

// diskEntry is one finished segment file.
type diskEntry struct {
	session *Session
	reuse   string       // the pipeline's quality or track (Pipeline.reuseKey)
	last    func() int32 // the segment its pipeline's player asked for last
	seg     int32
	path    string
	size    int64
}

// diskBudget keeps the finished segments of every session, oldest first, and removes the oldest
// ones past the caps.
type diskBudget struct {
	perSession, total int64

	mu        sync.Mutex
	order     *list.List // of *diskEntry, oldest first
	byPath    map[string]*list.Element
	used      map[*Session]int64
	totalUsed int64
}

func newDiskBudget(perSession, total int64) *diskBudget {
	if perSession <= 0 {
		perSession = DefaultSessionDiskCap
	}
	if total <= 0 {
		total = DefaultTotalDiskCap
	}
	return &diskBudget{perSession: perSession, total: total, order: list.New(),
		byPath: map[string]*list.Element{}, used: map[*Session]int64{}}
}

// add records a segment p just finished, then removes the oldest segments past the caps.
func (b *diskBudget) add(p *Pipeline, seg int32, path string) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	e := &diskEntry{session: p.session, reuse: p.reuseKey, last: p.lastRequested.Load, seg: seg, path: path, size: info.Size()}
	b.mu.Lock()
	if _, known := b.byPath[path]; known {
		b.mu.Unlock()
		return
	}
	b.byPath[path] = b.order.PushBack(e)
	b.used[e.session] += e.size
	b.totalUsed += e.size
	victims := b.overLocked(e.session)
	b.mu.Unlock()
	for _, v := range victims {
		v.session.evictSegment(v.reuse, v.seg, v.path)
	}
}

// overLocked takes out of the accounting, and returns, the oldest unprotected segments to remove
// so that s is within its cap and all sessions within theirs.
func (b *diskBudget) overLocked(s *Session) []*diskEntry {
	var victims []*diskEntry
	take := func(within func(*diskEntry) bool, over func() bool) {
		for el := b.order.Front(); el != nil && over(); {
			next := el.Next()
			e := el.Value.(*diskEntry)
			if within(e) && !e.protected() && !e.session.segmentBusy(e.reuse, e.seg) {
				b.removeLocked(el)
				victims = append(victims, e)
			}
			el = next
		}
	}
	take(func(e *diskEntry) bool { return e.session == s }, func() bool { return b.used[s] > b.perSession })
	take(func(*diskEntry) bool { return true }, func() bool { return b.totalUsed > b.total })
	return victims
}

// protected reports whether the segment is the one its pipeline's player asked for last, or one
// of the next three.
func (e *diskEntry) protected() bool {
	last := e.last()
	return e.seg >= last && e.seg <= last+protectedAhead
}

func (b *diskBudget) removeLocked(el *list.Element) {
	e := b.order.Remove(el).(*diskEntry)
	delete(b.byPath, e.path)
	b.used[e.session] -= e.size
	if b.used[e.session] <= 0 {
		delete(b.used, e.session)
	}
	b.totalUsed -= e.size
}

// forgetSession drops a destroyed session's segments from the accounting (its folder is removed
// with it).
func (b *diskBudget) forgetSession(s *Session) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for el := b.order.Front(); el != nil; {
		next := el.Next()
		if el.Value.(*diskEntry).session == s {
			b.removeLocked(el)
		}
		el = next
	}
}

// usage returns the bytes s keeps and the bytes all sessions keep.
func (b *diskBudget) usage(s *Session) (int64, int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used[s], b.totalUsed
}
