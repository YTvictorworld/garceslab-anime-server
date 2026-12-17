// Package catalogcache is the catalog's two-level, cache-first AniList cache (PLAN §8.8): L1, a
// small LRU in memory, and L2, the catalog_cache table of catalog-cache.db in the data folder.
// A catalog read looks in L1, then L2, then asks AniList; identical requests made at the same
// time are joined into one AniList call; when AniList fails, an expired answer is served.
// Per-user data (collections, viewer, stats, list changes) is not cached here.
package catalogcache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"golang.org/x/sync/singleflight"
)

// Cache is the store shared by every client Wrap returns: L1, L2, the in-flight requests and the
// counters. Open it with Open; Start runs the cleanup; Close stops it and closes the database.
type Cache struct {
	policy Policy
	logger zerolog.Logger
	now    func() time.Time

	l1     *memory
	l2     *disk
	flight singleflight.Group

	hitsMu      sync.Mutex
	pendingHits map[string]*hit // L1 hits not yet written to L2, by flight key

	counters counters

	// Background work (the cleanup loop, refreshes while AniList is down) ends on Close.
	ctx        context.Context
	cancel     context.CancelFunc
	background sync.WaitGroup
	closeMu    sync.Mutex
	closed     bool
	started    bool
}

type counters struct {
	l1Hits, l2Hits, misses, coalesced, upstreamErrors, staleServed, diskErrors atomic.Uint64
}

// Stats is a snapshot of the cache's counters since it was opened (Cache.Stats, logged by the
// cleanup loop).
type Stats struct {
	MemoryHits     uint64 `json:"memoryHits"`     // answered from L1
	DiskHits       uint64 `json:"diskHits"`       // answered from L2
	Misses         uint64 `json:"misses"`         // asked AniList
	Coalesced      uint64 `json:"coalesced"`      // joined another identical request in flight
	UpstreamErrors uint64 `json:"upstreamErrors"` // AniList answered with an error
	StaleServed    uint64 `json:"staleServed"`    // an expired answer served because AniList failed or is down
	DiskErrors     uint64 `json:"diskErrors"`     // catalog-cache.db could not be read or written
	MemoryEntries  int    `json:"memoryEntries"`
	MemoryEvicted  uint64 `json:"memoryEvicted"`
	DiskRows       int64  `json:"diskRows"`
	DiskExpired    int64  `json:"diskExpired"` // rows kept only for the "AniList is down" fallback
}

// Option changes how Open builds the cache (tests).
type Option func(*Cache)

// WithPolicy replaces DefaultPolicy.
func WithPolicy(p Policy) Option { return func(c *Cache) { c.policy = p } }

// WithClock replaces time.Now.
func WithClock(now func() time.Time) Option { return func(c *Cache) { c.now = now } }

// Open opens the cache with <dataDir>/catalog-cache.db as L2 (created if missing). An empty
// dataDir keeps L2 in memory (tests).
func Open(dataDir string, logger zerolog.Logger, opts ...Option) (*Cache, error) {
	c := &Cache{policy: DefaultPolicy(), logger: logger, now: time.Now, pendingHits: make(map[string]*hit)}
	for _, o := range opts {
		o(c)
	}
	l2, err := openDisk(dataDir)
	if err != nil {
		return nil, err
	}
	c.l2 = l2
	c.l1 = newMemory(c.policy.MemoryEntries)
	c.ctx, c.cancel = context.WithCancel(context.Background())
	return c, nil
}

// Path is the file of L2 (":memory:" in tests).
func (c *Cache) Path() string { return c.l2.path }

// Start runs the cleanup (every Policy.CleanupEvery: expired rows past the stale window, the
// size bound, a stats line in the log) and writes the memory hit counters to L2 (every
// Policy.HitFlushEvery), until Close. Calling it again does nothing.
func (c *Cache) Start() {
	c.closeMu.Lock()
	if c.closed || c.started {
		c.closeMu.Unlock()
		return
	}
	c.started = true
	c.closeMu.Unlock()

	c.goBackground(func() {
		c.Cleanup()
		cleanup := time.NewTicker(c.policy.CleanupEvery)
		defer cleanup.Stop()
		flush := time.NewTicker(c.policy.HitFlushEvery)
		defer flush.Stop()
		for {
			select {
			case <-c.ctx.Done():
				return
			case <-flush.C:
				c.flushHits()
			case <-cleanup.C:
				c.Cleanup()
			}
		}
	})
}

// Close stops the background work, writes the pending hit counters and closes L2. Reads made
// after Close still work: they skip L2 and ask AniList. Close can be called more than once.
func (c *Cache) Close() error { return c.CloseContext(context.Background()) }

// CloseContext is Close with a bound: the AniList requests in flight are canceled, and if the
// background work still hasn't ended when ctx ends (an AniList client that ignores
// cancellation), it gives up waiting and returns ctx's error; L2 is closed either way.
func (c *Cache) CloseContext(ctx context.Context) error {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return nil
	}
	c.closed = true
	c.closeMu.Unlock()

	c.cancel() // also cancels the AniList requests in flight (fetchShared)
	done := make(chan struct{})
	go func() {
		c.background.Wait()
		close(done)
	}()
	var waitErr error
	select {
	case <-done:
	case <-ctx.Done():
		waitErr = fmt.Errorf("catalog cache: background work still running at close: %w", ctx.Err())
	}
	c.flushHits()
	return errors.Join(waitErr, c.l2.close())
}

func (c *Cache) isClosed() bool {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	return c.closed
}

// track adds one piece of work Close waits for (the caller calls c.background.Done when it
// ends). It returns false, and adds nothing, once the cache is closed.
func (c *Cache) track() bool {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closed {
		return false
	}
	c.background.Add(1)
	return true
}

// goBackground runs fn on a goroutine Close waits for; after Close, fn doesn't run.
func (c *Cache) goBackground(fn func()) {
	if !c.track() {
		return
	}
	go func() {
		defer c.background.Done()
		fn()
	}()
}

// Cleanup deletes the rows that expired more than Policy.StaleFor ago and keeps L2 under
// Policy.MaxDiskBytes, then logs the stats. Start runs it periodically.
func (c *Cache) Cleanup() {
	if c.isClosed() {
		return
	}
	c.flushHits()
	deleted, err := c.l2.cleanup(c.ctx, c.now(), c.policy.StaleFor, c.policy.MaxDiskBytes)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			c.counters.diskErrors.Add(1)
			c.logger.Warn().Err(err).Msg("catalog cache: Cleanup failed")
		}
		return
	}
	s := c.Stats()
	c.logger.Info().
		Int64("deleted", deleted).
		Uint64("memoryHits", s.MemoryHits).
		Uint64("diskHits", s.DiskHits).
		Uint64("misses", s.Misses).
		Uint64("coalesced", s.Coalesced).
		Uint64("staleServed", s.StaleServed).
		Uint64("upstreamErrors", s.UpstreamErrors).
		Int("memoryEntries", s.MemoryEntries).
		Int64("diskRows", s.DiskRows).
		Msg("catalog cache: Stats")
}

// Stats returns the counters and the current sizes of L1 and L2.
func (c *Cache) Stats() Stats {
	size, evicted := c.l1.stats()
	s := Stats{
		MemoryHits:     c.counters.l1Hits.Load(),
		DiskHits:       c.counters.l2Hits.Load(),
		Misses:         c.counters.misses.Load(),
		Coalesced:      c.counters.coalesced.Load(),
		UpstreamErrors: c.counters.upstreamErrors.Load(),
		StaleServed:    c.counters.staleServed.Load(),
		DiskErrors:     c.counters.diskErrors.Load(),
		MemoryEntries:  size,
		MemoryEvicted:  evicted,
	}
	if !c.isClosed() {
		s.DiskRows, s.DiskExpired, _ = c.l2.count(context.Background(), c.now())
	}
	return s
}

// countHit counts a hit of the row (bucket, key) in memory; flushHits writes it to L2.
func (c *Cache) countHit(fkey, bucket, key string) {
	c.hitsMu.Lock()
	defer c.hitsMu.Unlock()
	h, ok := c.pendingHits[fkey]
	if !ok {
		h = &hit{bucket: bucket, key: key}
		c.pendingHits[fkey] = h
	}
	h.count++
	h.last = c.now()
}

// flushHits writes the counted hits to L2 (hits, last_hit_at).
func (c *Cache) flushHits() {
	c.hitsMu.Lock()
	if len(c.pendingHits) == 0 {
		c.hitsMu.Unlock()
		return
	}
	hits := make([]hit, 0, len(c.pendingHits))
	for _, h := range c.pendingHits {
		hits = append(hits, *h)
	}
	c.pendingHits = make(map[string]*hit)
	c.hitsMu.Unlock()

	if err := c.l2.addHits(context.Background(), hits); err != nil {
		c.counters.diskErrors.Add(1)
		c.logger.Debug().Err(err).Msg("catalog cache: Could not write the hit counters")
	}
}

// fetchFunc asks AniList (through the wrapped client) for one answer and reports how it went
// to the AniList health state.
type fetchFunc func(ctx context.Context) (any, error)

// request is one catalog read.
type request struct {
	scope  string // "anon" or "auth": answers of a logged-in client are kept apart
	bucket string
	key    string
	// expiry may shorten the TTL from the answer (an airing anime expires when its next
	// episode airs). nil: the bucket's TTL.
	expiry func(value any, ttlEnd time.Time) time.Time
}

func (r request) rowKey() string    { return r.scope + "|" + r.key }
func (r request) flightKey() string { return r.bucket + "|" + r.rowKey() }

// get answers r: L1, then L2, then AniList (one call for identical requests in flight). It
// returns the JSON of the answer; the caller decodes its own copy.
func (c *Cache) get(ctx context.Context, up *upstream, r request, fetch fetchFunc) ([]byte, error) {
	now := c.now()
	fkey := r.flightKey()
	log := c.logger.Debug().Str("bucket", r.bucket).Str("key", r.rowKey())

	// An expired answer is a fallback only within the stale window (Policy.StaleFor); older
	// ones are never served, on any path, even before the cleanup deletes them.
	oldest := now.Add(-c.policy.StaleFor)
	var stale *entry
	if e, ok := c.l1.get(fkey); ok {
		if now.Before(e.expiresAt) {
			c.counters.l1Hits.Add(1)
			c.countHit(fkey, r.bucket, r.rowKey())
			log.Msg("catalog cache: Hit (memory)")
			return e.value, nil
		}
		if !e.expiresAt.Before(oldest) {
			stale = &e
		}
	}
	if !c.isClosed() {
		e, ok, err := c.l2.get(ctx, r.bucket, r.rowKey(), oldest)
		switch {
		case err != nil:
			c.counters.diskErrors.Add(1)
			c.logger.Warn().Err(err).Str("bucket", r.bucket).Msg("catalog cache: Could not read catalog-cache.db")
		case ok && now.Before(e.expiresAt):
			c.counters.l2Hits.Add(1)
			c.l1.put(fkey, e)
			c.countHit(fkey, r.bucket, r.rowKey())
			log.Msg("catalog cache: Hit (disk)")
			return e.value, nil
		case ok && (stale == nil || e.fetchedAt.After(stale.fetchedAt)):
			stale = &e
		}
	}

	// AniList is marked down: an expired answer at once, and a refresh in the background.
	if stale != nil && !up.isWorking() {
		c.counters.staleServed.Add(1)
		log.Msg("catalog cache: AniList is down, serving an expired answer")
		c.goBackground(func() { _, _, _ = c.fetchShared(c.ctx, r, fetch) })
		return stale.value, nil
	}

	log.Msg("catalog cache: Miss")
	value, err, shared := c.fetchShared(ctx, r, fetch)
	if shared {
		c.counters.coalesced.Add(1)
	}
	if err != nil {
		if stale != nil {
			c.counters.staleServed.Add(1)
			c.logger.Debug().Err(err).Str("bucket", r.bucket).Str("key", r.rowKey()).Msg("catalog cache: AniList failed, serving an expired answer")
			return stale.value, nil
		}
		return nil, err
	}
	return value, nil
}

// fetchShared asks AniList once for every identical request in flight (joined: this caller
// waited for another one's request). The request runs without the caller's cancellation (other
// callers may be waiting for it) but with Policy.FetchTimeout, and Close cancels it; each caller
// stops waiting when its own context ends.
func (c *Cache) fetchShared(ctx context.Context, r request, fetch fetchFunc) ([]byte, error, bool) {
	ran := false // this caller's function ran: it is the one that asked AniList
	ch := c.flight.DoChan(r.flightKey(), func() (any, error) {
		ran = true
		// Close waits for the request (singleflight runs it on its own goroutine).
		if c.track() {
			defer c.background.Done()
		}
		// Not the caller's cancellation (others may wait for this request), but a deadline,
		// and Close cancels it: a hung AniList can't keep this flight, or Close, waiting.
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.policy.FetchTimeout)
		defer cancel()
		stop := context.AfterFunc(c.ctx, cancel)
		defer stop()
		value, _, err := c.fetch(fctx, r, fetch)
		return value, err
	})
	select {
	case res := <-ch:
		// The result is sent after the function returned, so reading ran here is safe.
		joined := res.Shared && !ran
		if res.Err != nil {
			return nil, res.Err, joined
		}
		return res.Val.([]byte), nil, joined
	case <-ctx.Done():
		return nil, ctx.Err(), false
	}
}

// fetch asks AniList (fetch also reports the result to the health state) and stores a good
// answer in L1 and L2.
func (c *Cache) fetch(ctx context.Context, r request, fetch fetchFunc) ([]byte, entry, error) {
	c.counters.misses.Add(1)
	res, err := fetch(ctx)
	if err != nil {
		c.counters.upstreamErrors.Add(1)
		return nil, entry{}, err
	}
	value, err := json.Marshal(res)
	if err != nil {
		return nil, entry{}, err
	}
	now := c.now()
	e := entry{value: value, fetchedAt: now, expiresAt: now.Add(c.policy.ttl(r.bucket))}
	if r.expiry != nil {
		e.expiresAt = r.expiry(res, e.expiresAt)
	}
	fkey := r.flightKey()
	c.l1.put(fkey, e)
	if !c.isClosed() {
		// Its own context: the request's may be at its deadline, the answer is already here.
		if err := c.l2.put(context.Background(), r.bucket, r.rowKey(), e); err != nil && !c.isClosed() {
			// (A write racing with Close, after CloseContext gave up waiting, is not an error.)
			c.counters.diskErrors.Add(1)
			c.logger.Warn().Err(err).Str("bucket", r.bucket).Msg("catalog cache: Could not write catalog-cache.db")
		}
	}
	return value, e, nil
}
