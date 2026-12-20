package anilistcache

import (
	"context"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	"sync"
	"sync/atomic"
	"time"
)

// Health is the AniList health state shared by every cache layer of the process: whether
// caching is on, whether AniList is marked working, the last client given to a cache layer
// (the one the health check probes) and the recent failures.
//
// Garceslab Anime (S-17b): this used to be package variables, with the two loops below
// started in init. The process now keeps one Health, created at startup (core.NewApp) and
// passed to every cache layer; Start runs the same loops, for the life of the process.
type Health struct {
	ShouldCache atomic.Bool
	IsWorking   atomic.Bool
	// anilistClient is the last client given to NewCacheLayer, always stored as a lastClient.
	// Garceslab Anime (#190): it stored the client itself, and an atomic.Value panics when a
	// later value has another concrete type, so a second kind of client made NewCacheLayer
	// panic. The wrapper type never changes.
	anilistClient atomic.Value

	// catalogCache is the catalog module's cache-first cache (PLAN §8.8), set once at startup
	// by core.NewApp before any cache layer is built. NewCacheLayer hands out the client it
	// wraps around the layer. Unset (mobile/, tests): the cache layer answers everything,
	// network first, as before.
	catalogCache atomic.Pointer[catalogCacheBox]

	failureTracking      []failureRecord
	failureTrackingMutex sync.RWMutex

	startOnce sync.Once
	closeOnce sync.Once
	stop      chan struct{}
	loops     sync.WaitGroup
}

type catalogCacheBox struct{ cache anilist.CatalogCache }

// UseCatalogCache makes every cache layer built after it sit behind cache: catalog reads come
// from the catalog cache first (nil: none, the default).
func (h *Health) UseCatalogCache(cache anilist.CatalogCache) {
	if cache == nil {
		h.catalogCache.Store(nil)
		return
	}
	h.catalogCache.Store(&catalogCacheBox{cache: cache})
}

// CatalogCache returns the catalog cache set by UseCatalogCache (nil: none).
func (h *Health) CatalogCache() anilist.CatalogCache {
	if box := h.catalogCache.Load(); box != nil {
		return box.cache
	}
	return nil
}

// lastClient is the one type stored in Health.anilistClient.
type lastClient struct {
	client anilist.AnilistClient
}

// setLastClient records the client the health check probes.
func (h *Health) setLastClient(client anilist.AnilistClient) {
	h.anilistClient.Store(lastClient{client: client})
}

// lastClient returns the client the health check probes (nil if none yet).
func (h *Health) lastClient() anilist.AnilistClient {
	last, _ := h.anilistClient.Load().(lastClient)
	return last.client
}

type failureRecord struct {
	timestamp time.Time
	err       error
}

const (
	failureWindow     = 30 * time.Second // time window to consider failures
	failureThreshold  = 4                // number of failures needed to mark as down
	cleanupInterval   = 5 * time.Minute  // how often to clean up old failure records
	maxFailureRecords = 50               // maximum number of failure records to keep
	healthCheckDelay  = 10 * time.Second // how often the health check runs
)

// NewHealth returns a health state with caching on and AniList marked working. Its loops
// don't run until Start.
func NewHealth() *Health {
	h := &Health{
		failureTracking: make([]failureRecord, 0),
		stop:            make(chan struct{}),
	}
	h.ShouldCache.Store(true)
	h.IsWorking.Store(true)
	return h
}

// Start runs the health check (every 10 s) and the cleanup of old failure records (every
// 5 min) until Close. The app calls it once and never closes it (the loops live as long as
// the process). Calling it again does nothing.
func (h *Health) Start() {
	h.startOnce.Do(func() {
		h.loops.Add(2)
		go func() {
			defer h.loops.Done()
			// Every 10 seconds, check if the AniList client is working
			for {
				select {
				case <-h.stop:
					return
				case <-time.After(healthCheckDelay):
				}
				h.check()
			}
		}()

		// periodic cleanup of old failure records
		go func() {
			defer h.loops.Done()
			ticker := time.NewTicker(cleanupInterval)
			defer ticker.Stop()
			for {
				select {
				case <-h.stop:
					return
				case <-ticker.C:
				}
				h.cleanupOldFailures()
			}
		}()
	})
}

// Close stops the loops started by Start and waits for them. It can be called more than once.
func (h *Health) Close() {
	h.closeOnce.Do(func() { close(h.stop) })
	h.loops.Wait()
}

// check is one run of the health check: while AniList is marked down (and caching is on), ask
// the last client for anime 1; mark AniList working again if that succeeds.
func (h *Health) check() {
	if !h.ShouldCache.Load() {
		h.IsWorking.Store(true)
		return
	}
	if h.IsWorking.Load() {
		return
	}
	anilistClient := h.lastClient()
	if anilistClient == nil {
		h.IsWorking.Store(true)
		return
	}
	_, err := anilistClient.BaseAnimeByID(context.Background(), new(1))
	if err != nil {
		h.IsWorking.Store(false)
	} else {
		h.clearFailureTracking()
		events.GlobalWSEventManager().SendEvent(events.InfoToast, "The AniList API is back online")
		h.IsWorking.Store(true)
	}
}

// addFailureRecord adds a new failure record to the tracking
func (h *Health) addFailureRecord(err error) {
	h.failureTrackingMutex.Lock()
	defer h.failureTrackingMutex.Unlock()

	now := time.Now()
	h.failureTracking = append(h.failureTracking, failureRecord{
		timestamp: now,
		err:       err,
	})

	// keep only the most recent records
	if len(h.failureTracking) > maxFailureRecords {
		h.failureTracking = h.failureTracking[len(h.failureTracking)-maxFailureRecords:]
	}
}

// getRecentFailureCount returns the number of failures within the failure window
func (h *Health) getRecentFailureCount() int {
	h.failureTrackingMutex.RLock()
	defer h.failureTrackingMutex.RUnlock()

	now := time.Now()
	cutoff := now.Add(-failureWindow)
	count := 0

	for _, record := range h.failureTracking {
		if record.timestamp.After(cutoff) {
			count++
		}
	}

	return count
}

// cleanupOldFailures removes failure records older than the failure window
func (h *Health) cleanupOldFailures() {
	h.failureTrackingMutex.Lock()
	defer h.failureTrackingMutex.Unlock()

	now := time.Now()
	cutoff := now.Add(-failureWindow)
	validRecords := make([]failureRecord, 0, len(h.failureTracking))

	for _, record := range h.failureTracking {
		if record.timestamp.After(cutoff) {
			validRecords = append(validRecords, record)
		}
	}

	h.failureTracking = validRecords
}

// clearFailureTracking clears all failure records (called when API comes back online)
func (h *Health) clearFailureTracking() {
	h.failureTrackingMutex.Lock()
	defer h.failureTrackingMutex.Unlock()
	h.failureTracking = h.failureTracking[:0]
}
