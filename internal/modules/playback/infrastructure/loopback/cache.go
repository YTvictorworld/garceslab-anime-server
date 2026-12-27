package loopback

import (
	"container/list"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

// The sessions' file cache (#100, found on the test server): what an ffmpeg downloaded is kept on
// disk so the session's other ffmpegs (another tier, the audio, a seek back) read it from there.
// It used to be Seanime's FileStream: one file per session in the system's temporary folder (a
// RAM disk in the container) that grew to the whole episode, since the GPU converts faster than
// the episode plays; a 1.4 GB episode was all cached in 5 minutes, and two or three Blu-ray
// releases (4-8 GB each) could fill the RAM.
//
// Now the cache is a set of pieces (one file per upstream chunk the readers fetched, at most
// Server.chunk bytes) in a folder of the server's data directory, on disk, with two caps: one per
// session and one for all sessions. Past either, the least recently read pieces go first, so
// what stays is a window around where the readers are; a piece read again after it went is
// fetched again from the service. The bytes an answer is still writing (one chunk per reader at
// most) count once their piece is complete. The cache is only a help: when a piece can't be
// written (the folder was emptied, the disk is full) the answer goes on from the service without
// it.

const (
	// DefaultSessionCacheCap is the most bytes of cached pieces one session keeps (about 8
	// minutes of an 8.8 Mbps release).
	DefaultSessionCacheCap int64 = 512 << 20
	// DefaultTotalCacheCap is the most bytes of cached pieces all sessions keep (three viewers'
	// worth).
	DefaultTotalCacheCap int64 = 1536 << 20
)

// cacheStore is the cache of every session of a server: the pieces in least-recently-read order
// and the bytes each session and all keep. One lock guards it all; files are written, read and
// removed outside it.
type cacheStore struct {
	dir               string
	perSession, total int64

	mu        sync.Mutex
	lru       *list.List // of *cachedPiece, least recently read first
	totalUsed int64
	next      int64 // names the pieces' files and the sessions' folders
}

// cachedPiece is one complete piece: bytes start..end of the file, in path.
type cachedPiece struct {
	owner      *sessionCache
	start, end int64
	path       string
	el         *list.Element
}

// sessionCache is one session's part of the store.
type sessionCache struct {
	store  *cacheStore
	dir    string
	pieces map[*cachedPiece]struct{}
	used   int64
	closed bool
}

func newCacheStore(dir string, perSession, total int64) *cacheStore {
	if perSession <= 0 {
		perSession = DefaultSessionCacheCap
	}
	if total <= 0 {
		total = DefaultTotalCacheCap
	}
	return &cacheStore{dir: dir, perSession: perSession, total: total, lru: list.New()}
}

// session makes a session's cache; its folder is made with its first piece.
func (c *cacheStore) session(id string) *sessionCache {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next++
	return &sessionCache{store: c, dir: filepath.Join(c.dir, fmt.Sprintf("%s-%d", id, c.next)), pieces: map[*cachedPiece]struct{}{}}
}

// usage returns the bytes the session keeps and the bytes all sessions keep.
func (c *cacheStore) usage(sc *sessionCache) (int64, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return sc.used, c.totalUsed
}

// open returns the cached piece that holds pos, open for reading, and its last byte (the piece
// that goes furthest, when several hold it). The piece counts as just read. A piece whose file
// is gone (the folder was emptied: Settings' "clear the transcode cache") is forgotten and the
// next one is tried; none left is a miss: ok is false. A piece evicted after the open still
// reads (the folder entry goes, not the data).
func (sc *sessionCache) open(pos int64) (f *os.File, start, end int64, ok bool) {
	c := sc.store
	for {
		c.mu.Lock()
		var best *cachedPiece
		if !sc.closed {
			for p := range sc.pieces {
				if p.start <= pos && p.end >= pos && (best == nil || p.end > best.end) {
					best = p
				}
			}
		}
		if best != nil {
			c.lru.MoveToBack(best.el)
		}
		c.mu.Unlock()
		if best == nil {
			return nil, 0, 0, false
		}
		f, err := os.Open(best.path)
		if err == nil {
			return f, best.start, best.end, true
		}
		c.mu.Lock()
		if _, still := best.owner.pieces[best]; still {
			c.removeLocked(best) // a ghost: not accounted, never served again
		}
		c.mu.Unlock()
	}
}

// create opens a new file for the piece that starts at start (nil when the cache can't take it:
// the session ended, or the folder can't be written).
func (sc *sessionCache) create(start int64) *os.File {
	c := sc.store
	c.mu.Lock()
	if sc.closed {
		c.mu.Unlock()
		return nil
	}
	c.next++
	name := filepath.Join(sc.dir, strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(c.next, 10)+".part")
	c.mu.Unlock()
	if err := os.MkdirAll(sc.dir, 0o700); err != nil {
		return nil
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil
	}
	return f
}

// commit closes a piece's file and keeps its first n bytes as the piece start..start+n-1 (n 0:
// the file is removed), then removes the least recently read pieces past the caps (never this
// one).
func (sc *sessionCache) commit(f *os.File, start, n int64) {
	name := f.Name()
	_ = f.Close()
	c := sc.store
	c.mu.Lock()
	if n <= 0 || sc.closed {
		closed := sc.closed
		c.mu.Unlock()
		_ = os.Remove(name)
		if closed {
			_ = os.Remove(sc.dir) // made again by a create that raced with close: gone if empty
		}
		return
	}
	end := start + n - 1
	for q := range sc.pieces {
		if q.start <= start && q.end >= end {
			// Another answer cached these bytes meanwhile: one copy is enough.
			c.lru.MoveToBack(q.el)
			c.mu.Unlock()
			_ = os.Remove(name)
			return
		}
	}
	p := &cachedPiece{owner: sc, start: start, end: end, path: name}
	p.el = c.lru.PushBack(p)
	sc.pieces[p] = struct{}{}
	sc.used += n
	c.totalUsed += n
	var victims []string
	take := func(mine bool, over func() bool) {
		for el := c.lru.Front(); el != nil && over(); {
			next := el.Next()
			v := el.Value.(*cachedPiece)
			if v != p && (!mine || v.owner == sc) {
				c.removeLocked(v)
				victims = append(victims, v.path)
			}
			el = next
		}
	}
	take(true, func() bool { return sc.used > c.perSession })
	take(false, func() bool { return c.totalUsed > c.total })
	c.mu.Unlock()
	for _, v := range victims {
		_ = os.Remove(v)
	}
}

func (c *cacheStore) removeLocked(p *cachedPiece) {
	c.lru.Remove(p.el)
	delete(p.owner.pieces, p)
	p.owner.used -= p.end - p.start + 1
	c.totalUsed -= p.end - p.start + 1
}

// close forgets the session's pieces and removes its folder.
func (sc *sessionCache) close() {
	c := sc.store
	c.mu.Lock()
	if sc.closed {
		c.mu.Unlock()
		return
	}
	sc.closed = true
	for p := range sc.pieces {
		c.removeLocked(p)
	}
	c.mu.Unlock()
	_ = os.RemoveAll(sc.dir)
}
