package application

import (
	"context"
	"errors"
	"seanime/internal/modules/episodetags/contracts"
	"seanime/internal/modules/episodetags/domain"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Manager's tests use fakes of its ports: the providers' side (pacing, rate limits,
// failover) is tested in infrastructure/jikan, the disk in infrastructure/filecache, and the
// whole chain through the HTTP route in the module's own test (module_test.go).

// fakeClock is the Manager's clock in tests.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{t: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// fakeFetcher serves anime from a map: episode n is filler when fillers[n], recap when
// recaps[n]. An anime that isn't in the map is "not on MAL".
type fakeFetcher struct {
	clock    *fakeClock
	requests atomic.Int32

	mu    sync.Mutex
	anime map[int]fakeAnime
	err   error // when set, every fetch fails with it
}

type fakeAnime struct {
	episodes int
	fillers  map[int]bool
	recaps   map[int]bool
}

// bleach mimics Bleach (MAL 269): 366 episodes, 33 and 50 filler, 64-109 filler.
func bleach() fakeAnime {
	f := map[int]bool{33: true, 50: true}
	for n := 64; n <= 109; n++ {
		f[n] = true
	}
	return fakeAnime{episodes: 366, fillers: f, recaps: map[int]bool{110: true}}
}

func allCanon(n int) fakeAnime { return fakeAnime{episodes: n} }

func (f *fakeFetcher) set(malID int, a fakeAnime) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.anime[malID] = a
}

func (f *fakeFetcher) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeFetcher) FetchAll(ctx context.Context, malID int) (*domain.Entry, error) {
	f.requests.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	e := &domain.Entry{MalID: malID, FetchedAt: f.clock.Now(), Source: "fake", Episodes: map[int]domain.Kind{}}
	a, ok := f.anime[malID]
	if !ok {
		e.NotFound = true
		return e, nil
	}
	for n := 1; n <= a.episodes; n++ {
		e.Episodes[n] = domain.KindOf(a.fillers[n], a.recaps[n])
	}
	return e, nil
}

// memCache is a Cache in memory.
type memCache struct {
	mu      sync.Mutex
	entries map[int]domain.Entry
	loadErr error
	saves   int
}

func newMemCache() *memCache { return &memCache{entries: map[int]domain.Entry{}} }

func (c *memCache) Load(malID int) (*domain.Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.loadErr != nil {
		return nil, c.loadErr
	}
	e, ok := c.entries[malID]
	if !ok {
		return nil, nil
	}
	return &e, nil
}

func (c *memCache) Save(e *domain.Entry) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[e.MalID] = *e
	c.saves++
	return nil
}

func (c *memCache) saved(malID int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.entries[malID]
	return ok
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func newFakes() (*fakeClock, *fakeFetcher, *memCache) {
	clock := newFakeClock()
	return clock, &fakeFetcher{clock: clock, anime: map[int]fakeAnime{}}, newMemCache()
}

func testManager(t *testing.T, clock *fakeClock, fetcher Fetcher, cache Cache) *Manager {
	m := NewManager(Options{Fetcher: fetcher, Cache: cache})
	m.now = clock.Now
	m.Start()
	t.Cleanup(m.Stop)
	return m
}

func TestManagerPendingThenReadyAndCache(t *testing.T) {
	clock, fetcher, cache := newFakes()
	fetcher.set(269, bleach())
	fetcher.set(2, allCanon(12))
	m := testManager(t, clock, fetcher, cache)

	r := m.Get(269, false)
	assert.Equal(t, contracts.StatusPending, r.Status)
	assert.Equal(t, 269, r.MalID)
	assert.NotNil(t, r.Episodes)
	waitFor(t, func() bool { return m.Get(269, false).Status == contracts.StatusReady })

	r = m.Get(269, false)
	assert.True(t, r.HasNonCanon)
	assert.Equal(t, domain.KindFiller, r.Episodes["33"])
	assert.Equal(t, domain.KindCanon, r.Episodes["1"])
	assert.Equal(t, domain.KindRecap, r.Episodes["110"])
	assert.Len(t, r.Episodes, 366)
	assert.Equal(t, "fake", r.Source)
	assert.Equal(t, "2026-11-01T12:00:00Z", r.FetchedAt)
	assert.True(t, cache.saved(269))

	// All canon: ready, but nothing for the clients to show.
	m.Get(2, false)
	waitFor(t, func() bool { return m.Get(2, false).Status == contracts.StatusReady })
	assert.False(t, m.Get(2, false).HasNonCanon)

	// A new manager reads the cache without asking the providers.
	before := fetcher.requests.Load()
	m2 := testManager(t, clock, fetcher, cache)
	r = m2.Get(269, false)
	assert.Equal(t, contracts.StatusReady, r.Status)
	assert.Equal(t, domain.KindFiller, r.Episodes["64"])
	assert.Equal(t, before, fetcher.requests.Load())
}

func TestManagerRefreshIntervals(t *testing.T) {
	clock, fetcher, cache := newFakes()
	fetcher.set(2, allCanon(12))
	m := testManager(t, clock, fetcher, cache)

	m.Get(2, true)
	waitFor(t, func() bool { return m.Get(2, true).Status == contracts.StatusReady })
	assert.Equal(t, int32(1), fetcher.requests.Load())

	// Airing: fresh for a day, then served stale while it refreshes.
	clock.Advance(23 * time.Hour)
	assert.Equal(t, contracts.StatusReady, m.Get(2, true).Status)
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, int32(1), fetcher.requests.Load())

	clock.Advance(2 * time.Hour)
	fetcher.set(2, fakeAnime{episodes: 13, recaps: map[int]bool{13: true}})
	assert.Equal(t, contracts.StatusReady, m.Get(2, true).Status, "stale data is served while refreshing")
	waitFor(t, func() bool { return m.Get(2, true).HasNonCanon })
	assert.Equal(t, int32(2), fetcher.requests.Load())

	// Finished: the same entry is fresh for 30 days.
	clock.Advance(10 * 24 * time.Hour)
	m.Get(2, false)
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, int32(2), fetcher.requests.Load())
	clock.Advance(21 * 24 * time.Hour)
	m.Get(2, false)
	waitFor(t, func() bool { return fetcher.requests.Load() == 3 })
}

func TestManagerFailureIsUnavailableThenRetried(t *testing.T) {
	clock, fetcher, cache := newFakes()
	fetcher.set(7, allCanon(3))
	fetcher.setErr(errors.New("every provider is unavailable"))
	m := testManager(t, clock, fetcher, cache)

	assert.Equal(t, contracts.StatusPending, m.Get(7, false).Status)
	waitFor(t, func() bool { return m.Get(7, false).Status == contracts.StatusUnavailable })
	r := m.Get(7, false)
	assert.Equal(t, contracts.StatusUnavailable, r.Status, "no new fetch right after a failure")
	assert.Equal(t, 7, r.MalID)
	n := fetcher.requests.Load()
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, n, fetcher.requests.Load())

	fetcher.setErr(nil)
	clock.Advance(DefaultRetryAfterFailure)
	assert.Equal(t, contracts.StatusPending, m.Get(7, false).Status)
	waitFor(t, func() bool { return m.Get(7, false).Status == contracts.StatusReady })
}

func TestManagerNotOnMAL(t *testing.T) {
	clock, fetcher, cache := newFakes()
	m := testManager(t, clock, fetcher, cache)

	assert.Equal(t, contracts.StatusPending, m.Get(999999, false).Status)
	waitFor(t, func() bool { return m.Get(999999, false).Status == contracts.StatusUnavailable })
	r := m.Get(999999, false)
	assert.Equal(t, 999999, r.MalID)
	assert.NotNil(t, r.Episodes)
	assert.Empty(t, r.Episodes)
	assert.True(t, cache.saved(999999), "a 404 is remembered too")
	n := fetcher.requests.Load()

	// Not refetched before the not-found interval is over.
	clock.Advance(DefaultNotFoundTTL - time.Hour)
	m.Get(999999, false)
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, n, fetcher.requests.Load())
	clock.Advance(time.Hour)
	m.Get(999999, false)
	waitFor(t, func() bool { return fetcher.requests.Load() == n+1 })
}

func TestManagerUnreadableCacheIsFetchedAgain(t *testing.T) {
	clock, fetcher, cache := newFakes()
	fetcher.set(5, allCanon(2))
	cache.loadErr = errors.New("permission denied")
	m := testManager(t, clock, fetcher, cache)

	assert.Equal(t, contracts.StatusPending, m.Get(5, false).Status)
	waitFor(t, func() bool { return m.Get(5, false).Status == contracts.StatusReady })
}

func TestManagerWithoutCache(t *testing.T) {
	clock, fetcher, _ := newFakes()
	fetcher.set(1, allCanon(1))
	m := testManager(t, clock, fetcher, nil)

	assert.Equal(t, contracts.StatusPending, m.Get(1, false).Status)
	waitFor(t, func() bool { return m.Get(1, false).Status == contracts.StatusReady })
}

func TestManagerOfflineAndNil(t *testing.T) {
	var nilManager *Manager
	assert.Equal(t, contracts.StatusUnavailable, nilManager.Get(1, false).Status)

	_, fetcher, cache := newFakes()
	fetcher.set(1, allCanon(1))
	m := NewManager(Options{Fetcher: fetcher, Cache: cache, IsOffline: func() bool { return true }})
	m.Start()
	defer m.Stop()
	assert.Equal(t, contracts.StatusUnavailable, m.Get(1, false).Status)
	assert.Equal(t, contracts.StatusUnavailable, m.Get(0, false).Status)
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, int32(0), fetcher.requests.Load())
}

func TestManagerStopEndsTheWorker(t *testing.T) {
	clock, fetcher, cache := newFakes()
	m := NewManager(Options{Fetcher: fetcher, Cache: cache})
	m.now = clock.Now
	m.Stop() // before Start: nothing to stop
	m.Start()
	done := make(chan struct{})
	go func() {
		m.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		require.Fail(t, "Stop did not return")
	}
}
