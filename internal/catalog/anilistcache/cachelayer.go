package anilistcache

import (
	"context"
	"errors"
	"fmt"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"seanime/internal/util/result"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/rs/zerolog"
	"github.com/samber/lo"
)

type (
	// CacheLayer is a "network-first" wrapper around an AniList client that caches fetched data in cache files.
	// Garceslab Anime: in the server, the catalog module's cache-first cache sits in front of it
	// (Health.UseCatalogCache), so it only answers per-user data (collections, viewer, stats,
	// list changes, raw queries); without that cache (mobile/, tests) it answers everything.
	// It detects when the API client is not working and falls back to the cached data instead.
	// When the API client not working, it will still send the requests in the background and transition back to working state when the API client is working again.
	// Entry/progress updates are queued when the API client is not working; other mutations return an error.
	// Caching strategy:
	// - All queries to a specific media that IS in the anime collection or manga collection will be always cached/updated without limit
	// - Media that are NOT in the anime or manga collection will be bounded to a maximum of 10 entries
	CacheLayer struct {
		anilistClientRef   *util.Ref[anilist.AnilistClient]
		health             *Health // shared by every cache layer of the process
		fileCacher         *filecache.Cacher
		buckets            map[string]filecache.PermanentBucket
		logger             *zerolog.Logger
		collectionMediaIDs *result.Map[int, struct{}] // Track which media IDs are in collections
		// Garceslab Anime: when collections were last fetched (Unix nanoseconds, 0 = never).
		// Atomic because the collection tracking goroutines and the cache invalidation of a list
		// update write it concurrently (a data race when it was a plain time.Time).
		lastCollectionUpdate atomic.Int64
		logoutFunc           func() // called when an invalid token is detected
		// Garceslab Anime (#185): the user name of the last collection request (nil: none yet, or
		// asked without a name). The collections are cached per user name; the fallbacks that read
		// a cached collection back (a single media, a queued list change) use this user's.
		collectionUser         atomic.Pointer[string]
		pendingUpdateSyncMutex sync.Mutex
		// Garceslab Anime (#226): a read of a single media (the mediaBuckets) reads
		// mediaCacheGen before it sends its request. invalidateMediaCaches bumps it while it
		// holds mediaCacheMu, and every cache write of the answer holds mediaCacheMu (read lock)
		// and is skipped when the generation changed. So once invalidateMediaCaches returns, no
		// answer requested before it is in the cache, or written to it later. The lock is never
		// held across a request to AniList.
		mediaCacheGen atomic.Uint64
		mediaCacheMu  sync.RWMutex

		// Garceslab Anime (#118): the background work (queued update sync, cache writes,
		// collection tracking) is tied to the cache layer so Close can stop it and wait for
		// it. It used to run on goroutines nothing could stop.
		ctx        context.Context
		cancel     context.CancelFunc
		background sync.WaitGroup
		closeMu    sync.Mutex
		closed     bool
	}
)

const (
	AnimeCollectionBucket          = "anime-collection"
	AnimeCollectionTagsBucket      = "anime-collection-tags"
	AnimeCollectionRelationsBucket = "anime-collection-relations"
	MangaCollectionBucket          = "manga-collection"
	MangaCollectionTagsBucket      = "manga-collection-tags"
	BaseAnimeBucket                = "base-anime"
	BaseAnimeMalBucket             = "base-anime-mal"
	CompleteAnimeBucket            = "complete-anime"
	AnimeDetailsBucket             = "anime-details"
	BaseMangaBucket                = "base-manga"
	MangaDetailsBucket             = "manga-details"
	ViewerBucket                   = "viewer"
	ViewerStatsBucket              = "viewer-stats"
	StudioDetailsBucket            = "studio-details"
	AnimeAiringScheduleBucket      = "anime-airing-schedule"
	AnimeAiringScheduleRawBucket   = "anime-airing-schedule-raw"
	ListAnimeBucket                = "list-anime"
	ListRecentAnimeBucket          = "list-recent-anime"
	SearchBaseMangaBucket          = "search-base-manga"
	ListMangaBucket                = "list-manga"
	SearchBaseAnimeByIdsBucket     = "search-base-anime-by-ids"
	CustomQueryBucket              = "custom-query"
	PendingMediaListUpdatesBucket  = "pending-media-list-updates"

	maxNonCollectionCacheEntries      = 10
	maxNonCollectionMediaCacheEntries = 50
	// Collection update interval (refresh collection tracking every 30 minutes)
	collectionUpdateInterval = 30 * time.Minute
)

// NewCacheLayer returns a new instance of the global cache layer. health is the process-wide
// AniList health state (one per process, shared by every cache layer).
// An optional logoutFunc can be passed to perform server-side cleanup when an invalid token is detected.
func NewCacheLayer(health *Health, anilistClientRef *util.Ref[anilist.AnilistClient], logoutFunc ...func()) anilist.AnilistClient {
	fileCacher, err := filecache.NewCacher(anilistClientRef.Get().GetCacheDir())
	if err != nil {
		return anilistClientRef.Get()
	}

	buckets := make(map[string]filecache.PermanentBucket)
	buckets[AnimeCollectionBucket] = filecache.NewPermanentBucket(AnimeCollectionBucket)
	buckets[AnimeCollectionTagsBucket] = filecache.NewPermanentBucket(AnimeCollectionTagsBucket)
	buckets[AnimeCollectionRelationsBucket] = filecache.NewPermanentBucket(AnimeCollectionRelationsBucket)
	buckets[MangaCollectionBucket] = filecache.NewPermanentBucket(MangaCollectionBucket)
	buckets[MangaCollectionTagsBucket] = filecache.NewPermanentBucket(MangaCollectionTagsBucket)
	buckets[BaseAnimeBucket] = filecache.NewPermanentBucket(BaseAnimeBucket)
	buckets[BaseAnimeMalBucket] = filecache.NewPermanentBucket(BaseAnimeMalBucket)
	buckets[CompleteAnimeBucket] = filecache.NewPermanentBucket(CompleteAnimeBucket)
	buckets[AnimeDetailsBucket] = filecache.NewPermanentBucket(AnimeDetailsBucket)
	buckets[BaseMangaBucket] = filecache.NewPermanentBucket(BaseMangaBucket)
	buckets[MangaDetailsBucket] = filecache.NewPermanentBucket(MangaDetailsBucket)
	buckets[ViewerBucket] = filecache.NewPermanentBucket(ViewerBucket)
	buckets[ViewerStatsBucket] = filecache.NewPermanentBucket(ViewerStatsBucket)
	buckets[StudioDetailsBucket] = filecache.NewPermanentBucket(StudioDetailsBucket)
	buckets[AnimeAiringScheduleBucket] = filecache.NewPermanentBucket(AnimeAiringScheduleBucket)
	buckets[AnimeAiringScheduleRawBucket] = filecache.NewPermanentBucket(AnimeAiringScheduleRawBucket)
	buckets[ListAnimeBucket] = filecache.NewPermanentBucket(ListAnimeBucket)
	buckets[ListRecentAnimeBucket] = filecache.NewPermanentBucket(ListRecentAnimeBucket)
	buckets[SearchBaseMangaBucket] = filecache.NewPermanentBucket(SearchBaseMangaBucket)
	buckets[ListMangaBucket] = filecache.NewPermanentBucket(ListMangaBucket)
	buckets[SearchBaseAnimeByIdsBucket] = filecache.NewPermanentBucket(SearchBaseAnimeByIdsBucket)
	buckets[CustomQueryBucket] = filecache.NewPermanentBucket(CustomQueryBucket)
	buckets[PendingMediaListUpdatesBucket] = filecache.NewPermanentBucket(PendingMediaListUpdatesBucket)

	logger := util.NewLogger()

	var logout func()
	if len(logoutFunc) > 0 {
		logout = logoutFunc[0]
	}

	ctx, cancel := context.WithCancel(context.Background())
	cl := &CacheLayer{
		anilistClientRef:   anilistClientRef,
		health:             health,
		fileCacher:         fileCacher,
		buckets:            buckets,
		logger:             logger,
		collectionMediaIDs: result.NewMap[int, struct{}](),
		logoutFunc:         logout,
		ctx:                ctx,
		cancel:             cancel,
	}

	health.setLastClient(anilistClientRef.Get())
	cl.startQueuedUpdateSync()

	// Garceslab Anime (two-level catalog cache, PLAN §8.8): with the catalog module's cache set,
	// catalog reads go to it first and this layer keeps the per-user data (collections, viewer,
	// stats, list changes and their queue), network first as before.
	if catalog := health.CatalogCache(); catalog != nil {
		return catalog.Wrap(anilist.CatalogUpstream{
			PerUser:   cl,
			Client:    anilistClientRef.Get,
			Report:    cl.checkAndUpdateWorkingState,
			IsWorking: health.IsWorking.Load,
			Enabled:   health.ShouldCache.Load,
		})
	}
	return cl
}

var _ anilist.AnilistClient = (*CacheLayer)(nil)

// Close stops the background work of the cache layer (the queued update sync, background
// cache writes and refreshes) and waits for it to finish. Nothing is written to the cache
// folder by background work after Close returns. Calls made after Close still work, without
// background work. Close can be called more than once.
func (c *CacheLayer) Close() {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return
	}
	c.closed = true
	c.closeMu.Unlock()

	if c.cancel != nil {
		c.cancel()
	}
	c.background.Wait()
}

// goBackground runs fn on a goroutine that Close waits for. Once the cache layer is closed,
// fn doesn't run.
func (c *CacheLayer) goBackground(fn func()) {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return
	}
	c.background.Add(1)
	c.closeMu.Unlock()

	go func() {
		defer c.background.Done()
		fn()
	}()
}

// backgroundContext is canceled by Close.
func (c *CacheLayer) backgroundContext() context.Context {
	if c.ctx == nil {
		return context.Background()
	}
	return c.ctx
}

// CloseCacheLayer closes client if it is a cache layer, or the catalog cache's client in front
// of one (NewCacheLayer returns the client itself when the cache folder can't be opened).
func CloseCacheLayer(client anilist.AnilistClient) {
	if cl, ok := Layer(client); ok {
		cl.Close()
	}
}

// Layer returns the cache layer of client: client itself, or the one behind the catalog
// cache's client (its Unwrap method).
func Layer(client anilist.AnilistClient) (*CacheLayer, bool) {
	if w, ok := client.(interface{ Unwrap() anilist.AnilistClient }); ok {
		client = w.Unwrap()
	}
	cl, ok := client.(*CacheLayer)
	return cl, ok
}

func (c *CacheLayer) IsAuthenticated() bool {
	return c.anilistClientRef.Get().IsAuthenticated()
}

func (c *CacheLayer) GetCacheDir() string {
	return c.anilistClientRef.Get().GetCacheDir()
}

func (c *CacheLayer) CustomQuery(body []byte, logger *zerolog.Logger, token ...string) (interface{}, error) {
	// Use the stringified body as cache key
	cacheKey := string(body)
	bucket := c.buckets[CustomQueryBucket]

	// Try network first if API is working
	if c.health.IsWorking.Load() {
		res, err := c.anilistClientRef.Get().CustomQuery(body, logger, token...)
		c.checkAndUpdateWorkingState(err)

		if err == nil {
			c.goBackground(func() {
				if !c.health.ShouldCache.Load() {
					return
				}
				allData, err := filecache.GetAll[interface{}](c.fileCacher, filecache.NewBucket(bucket.Name(), 0))
				if err == nil && len(allData) >= maxNonCollectionCacheEntries {
					_ = c.fileCacher.DeletePermOldest(bucket)
				}

				if err := c.fileCacher.SetPerm(bucket, cacheKey, res); err != nil {
					c.logger.Warn().Err(err).Msg("anilist cache: Failed to cache custom query result")
				}
			})
			return res, nil
		}
	} else {
		// If API is not working, try it in the background to check if it's back
		c.goBackground(func() {
			res, err := c.anilistClientRef.Get().CustomQuery(body, logger, token...)
			c.checkAndUpdateWorkingState(err)
			if err == nil {
				// Cache the result for future use with bounded size
				allData, err := filecache.GetAll[interface{}](c.fileCacher, filecache.NewBucket(bucket.Name(), 0))
				if err == nil && len(allData) >= maxNonCollectionCacheEntries {
					_ = c.fileCacher.DeletePermOldest(bucket)
				}

				if err := c.fileCacher.SetPerm(bucket, cacheKey, res); err != nil {
					c.logger.Warn().Err(err).Msg("anilist cache: Failed to cache background custom query result")
				}
			}
		})
	}

	// Fall back to cache
	var cached interface{}
	found, err := c.fileCacher.GetPerm(bucket, cacheKey, &cached)
	if err != nil {
		return nil, fmt.Errorf("cache lookup failed: %w", err)
	}
	if !found {
		return nil, fmt.Errorf("no cached data available")
	}

	c.logger.Debug().Str("bucket", CustomQueryBucket).Str("key", cacheKey).Msg("anilist cache: Serving custom query from cache")
	return cached, nil
}

// checkAndUpdateWorkingState checks if the API client is working and updates the state
func (c *CacheLayer) checkAndUpdateWorkingState(err error) {
	if err != nil {
		// Skip context.Canceled errors, not indicative of API issues
		if errors.Is(err, context.Canceled) {
			return
		}

		// skip 404 errors
		if strings.Contains(err.Error(), "404") {
			return
		}
		// skip 429 errors
		if strings.Contains(err.Error(), "429") {
			return
		}

		// handle invalid token
		if isAnilistAuthError(err) {
			events.GlobalWSEventManager().SendEvent(events.ServerLoggedOutAnilist, "Your AniList session has expired. Please log in again.")
			if c.logoutFunc != nil {
				go c.logoutFunc()
			}
			return
		}

		// Add failure to tracking
		c.health.addFailureRecord(err)

		// Only mark as down if we have enough recent failures and are currently marked as working
		if c.health.IsWorking.Load() {
			recentFailures := c.health.getRecentFailureCount()
			if recentFailures >= failureThreshold {
				c.logger.Warn().
					Err(err).
					Int("recent_failures", recentFailures).
					Dur("within_window", failureWindow).
					Msg("anilist cache: Multiple API failures detected, switching to cache-only mode.")
				events.GlobalWSEventManager().SendEvent(events.WarningToast,
					fmt.Sprintf("The AniList API is experiencing issues (%d failures in %v), switching to cache-only mode.",
						recentFailures, failureWindow))
				c.health.IsWorking.Store(false)
			} else {
				c.logger.Debug().
					Err(err).
					Int("recent_failures", recentFailures).
					Int("threshold", failureThreshold).
					Msg("anilist cache: API failure recorded, monitoring for more failures")
			}
		}
	} else {
		// clear failure tracking and mark as working if not already
		if !c.health.IsWorking.Load() {
			c.logger.Info().Msg("anilist cache: API client is working again, switching back to network-first mode.")
			events.GlobalWSEventManager().SendEvent(events.InfoToast, "The AniList API is back online")
			c.health.IsWorking.Store(true)
		}
		c.health.clearFailureTracking()
	}
}

func isAnilistAuthError(err error) bool {
	if err == nil {
		return false
	}

	errStr := strings.ToLower(err.Error())
	return strings.Contains(errStr, "invalid token") || strings.Contains(errStr, "user not found")
}

// generateCacheKey generates a cache key from the given parameters
func (c *CacheLayer) generateCacheKey(params ...interface{}) string {
	var keyParts []string
	for _, param := range params {
		if param == nil {
			keyParts = append(keyParts, "nil")
			continue
		}
		switch v := param.(type) {
		case *int:
			if v != nil {
				keyParts = append(keyParts, strconv.Itoa(*v))
			} else {
				keyParts = append(keyParts, "nil")
			}
		case *string:
			if v != nil {
				keyParts = append(keyParts, *v)
			} else {
				keyParts = append(keyParts, "nil")
			}
		case *bool:
			if v != nil {
				keyParts = append(keyParts, strconv.FormatBool(*v))
			} else {
				keyParts = append(keyParts, "nil")
			}
		case []*int:
			tmp := make([]int, 0, len(v))
			for _, id := range v {
				if id != nil {
					tmp = append(tmp, *id)
				}
			}
			slices.Sort(tmp)
			for _, id := range tmp {
				keyParts = append(keyParts, strconv.Itoa(id))
			}
		case []*string:
			tmp := make([]string, 0, len(v))
			for _, s := range v {
				if s != nil {
					tmp = append(tmp, *s)
				}
			}
			slices.Sort(tmp)
			keyParts = append(keyParts, tmp...)
		default:
			keyParts = append(keyParts, fmt.Sprintf("%v", param))
		}
	}
	return lo.Reduce(keyParts, func(acc, item string, _ int) string {
		if acc == "" {
			return item
		}
		return acc + "-" + item
	}, "")
}

// rememberCollectionUser records the user name of a collection request (a copy of it).
func (c *CacheLayer) rememberCollectionUser(userName *string) {
	if userName == nil {
		c.collectionUser.Store(nil)
		return
	}
	name := *userName
	c.collectionUser.Store(&name)
}

// collectionCacheKey is the cache key of a collection ("collection", "collection-relations")
// of the last user a collection was asked for. Garceslab Anime (#185): the anime and manga
// collections had one key for every user name ("collection-nil"), so another account's cached
// list could be shown while AniList was down. Collections cached before that are under
// "collection-nil" and are found again only for requests without a user name.
func (c *CacheLayer) collectionCacheKey(prefix string) string {
	return c.generateCacheKey(prefix, c.collectionUser.Load())
}

// isInCollection checks if a media ID is in the user's collection
func (c *CacheLayer) isInCollection(mediaID int) bool {
	// Update collection tracking if needed
	c.updateCollectionTracking()
	_, ok := c.collectionMediaIDs.Get(mediaID)
	return ok
}

// lastCollectionUpdateTime returns when collections were last fetched (zero time if never).
func (c *CacheLayer) lastCollectionUpdateTime() time.Time {
	ns := c.lastCollectionUpdate.Load()
	if ns == 0 {
		return time.Time{}
	}
	return time.Unix(0, ns)
}

// updateCollectionTracking updates the collection media IDs tracking
func (c *CacheLayer) updateCollectionTracking() {
	if time.Since(c.lastCollectionUpdateTime()) < collectionUpdateInterval {
		return
	}

	c.goBackground(func() {
		defer func() {
			c.lastCollectionUpdate.Store(time.Now().UnixNano())
		}()

		// Try to fetch anime collection
		if animeCollection, err := c.anilistClientRef.Get().AnimeCollection(c.backgroundContext(), nil); err == nil && animeCollection != nil {
			for _, list := range animeCollection.MediaListCollection.Lists {
				if list != nil {
					for _, entry := range list.Entries {
						if entry != nil && entry.Media != nil {
							c.collectionMediaIDs.Set(entry.Media.ID, struct{}{})
						}
					}
				}
			}
		}

		// Try to fetch manga collection
		if mangaCollection, err := c.anilistClientRef.Get().MangaCollection(c.backgroundContext(), nil); err == nil && mangaCollection != nil {
			for _, list := range mangaCollection.MediaListCollection.Lists {
				if list != nil {
					for _, entry := range list.Entries {
						if entry != nil && entry.Media != nil {
							c.collectionMediaIDs.Set(entry.Media.ID, struct{}{})
						}
					}
				}
			}
		}
	})
}

// mediaBuckets are the caches of a single media that invalidateMediaCaches clears.
var mediaBuckets = []string{
	BaseAnimeBucket,
	CompleteAnimeBucket,
	AnimeDetailsBucket,
	BaseMangaBucket,
	MangaDetailsBucket,
}

func isMediaBucket(bucketName string) bool {
	return slices.Contains(mediaBuckets, bucketName)
}

// mediaFetch says how a network-first read got its answer.
type mediaFetch struct {
	gen     uint64 // mediaCacheGen before the request was sent
	fetched bool   // the answer came from AniList (false: from the cache)
}

// networkFirstGet performs a network-first get operation with caching
func networkFirstGet[T any](c *CacheLayer, bucketName string, cacheKey string, networkFn func() (*T, error)) (*T, error) {
	res, _, err := networkFirstGetMedia(c, bucketName, cacheKey, networkFn)
	return res, err
}

// networkFirstGetMedia is networkFirstGet that also says how the answer was got, for the
// bounded cache write of a single media.
//
// Garceslab Anime (#226): for the mediaBuckets, the generation is read before any request, and
// the answer is cached with setMediaPerm, so a request in flight when invalidateMediaCaches
// runs doesn't put its stale answer in the cache (the AniList-down background request too).
func networkFirstGetMedia[T any](c *CacheLayer, bucketName string, cacheKey string, networkFn func() (*T, error)) (*T, mediaFetch, error) {
	fetch := mediaFetch{gen: c.mediaCacheGen.Load(), fetched: true}
	if !c.health.ShouldCache.Load() {
		res, err := networkFn()
		return res, fetch, err
	}

	bucket := c.buckets[bucketName]
	setPerm := func(res *T) error {
		if isMediaBucket(bucketName) {
			return c.setMediaPerm(fetch.gen, bucket, cacheKey, res)
		}
		return c.fileCacher.SetPerm(bucket, cacheKey, res)
	}

	// Try network first if API is working
	if c.health.IsWorking.Load() {
		res, err := networkFn()
		c.checkAndUpdateWorkingState(err)

		if err == nil && res != nil {
			// Cache the successful result
			if err := setPerm(res); err != nil {
				c.logger.Warn().Err(err).Msg("anilist cache: Failed to cache result")
			}
			return res, fetch, nil
		}
	} else {
		// If API is not working, answer from the cache, then try it in the background to check
		// if it's back. Garceslab Anime: the cache is read first, so the caller always gets the
		// cached copy; read after, it raced with the background request writing a fresh one.
		cached, cacheErr := getPermFallback[T](c, bucketName, cacheKey, "anilist cache: Serving from cache")
		c.goBackground(func() {
			res, err := networkFn()
			c.checkAndUpdateWorkingState(err)
			if err == nil && res != nil {
				// Cache the result for future use
				if err := setPerm(res); err != nil {
					c.logger.Warn().Err(err).Msg("anilist cache: Failed to cache background result")
				}
			}
		})
		return cached, mediaFetch{gen: fetch.gen}, cacheErr
	}

	// Fall back to cache
	cached, err := getPermFallback[T](c, bucketName, cacheKey, "anilist cache: Serving from cache")
	return cached, mediaFetch{gen: fetch.gen}, err
}

// setMediaPerm caches an answer of a single media requested at generation gen, unless
// invalidateMediaCaches ran since then (then it writes nothing). It holds mediaCacheMu (read
// lock), so the write either ends before an invalidation starts (which then deletes it) or
// sees its new generation. It must not be called with mediaCacheMu held.
func (c *CacheLayer) setMediaPerm(gen uint64, bucket filecache.PermanentBucket, cacheKey string, data interface{}) error {
	c.mediaCacheMu.RLock()
	defer c.mediaCacheMu.RUnlock()
	if c.mediaCacheGen.Load() != gen {
		return nil
	}
	return c.fileCacher.SetPerm(bucket, cacheKey, data)
}

// getPermFallback reads the cached copy of a network-first read.
func getPermFallback[T any](c *CacheLayer, bucketName string, cacheKey string, msg string) (*T, error) {
	var cached T
	found, err := c.fileCacher.GetPerm(c.buckets[bucketName], cacheKey, &cached)
	if err != nil {
		return nil, fmt.Errorf("cache lookup failed: %w", err)
	}
	if !found {
		return nil, fmt.Errorf("no cached data available")
	}

	c.logger.Debug().Str("bucket", bucketName).Str("key", cacheKey).Msg(msg)
	return &cached, nil
}

// boundedCacheSet caches data with a limit on non-collection entries
//
// Garceslab Anime (#226): gen is mediaCacheGen read before the data was requested. If
// invalidateMediaCaches ran since then, the write is skipped: run after the invalidation, it
// put the stale copy back. The check and the whole write hold mediaCacheMu (read lock), as in
// setMediaPerm; nothing here takes it again.
func (c *CacheLayer) boundedCacheSet(gen uint64, bucketName string, cacheKey string, data interface{}, mediaID int) error {
	if !c.health.ShouldCache.Load() {
		return nil
	}
	c.mediaCacheMu.RLock()
	defer c.mediaCacheMu.RUnlock()
	if c.mediaCacheGen.Load() != gen {
		return nil
	}

	bucket := c.buckets[bucketName]

	// Always cache collection media
	if c.isInCollection(mediaID) {
		return c.fileCacher.SetPerm(bucket, cacheKey, data)
	}

	// For non-collection media, enforce the limit
	allData, err := filecache.GetAll[interface{}](c.fileCacher, filecache.NewBucket(bucket.Name(), 0))
	if err != nil {
		return err
	}

	// If we're at the limit, remove the oldest entry (simple FIFO for now)
	if len(allData) >= maxNonCollectionMediaCacheEntries {
		// Remove the first key we find (this is a simple implementation)
		for key := range allData {
			if err := c.fileCacher.DeletePerm(bucket, key); err == nil {
				break
			}
		}
	}

	return c.fileCacher.SetPerm(bucket, cacheKey, data)
}

// updateCollectionTrackingFromAnimeCollection updates collection tracking from anime collection
func (c *CacheLayer) updateCollectionTrackingFromAnimeCollection(collection *anilist.AnimeCollection) {
	if !c.health.ShouldCache.Load() {
		return
	}

	if !c.health.ShouldCache.Load() || collection == nil || collection.MediaListCollection == nil {
		return
	}

	for _, list := range collection.MediaListCollection.Lists {
		if list != nil {
			for _, entry := range list.Entries {
				if entry != nil && entry.Media != nil {
					c.collectionMediaIDs.Set(entry.Media.ID, struct{}{})
				}
			}
		}
	}
	c.lastCollectionUpdate.Store(time.Now().UnixNano())
}

func (c *CacheLayer) updateCollectionTrackingFromAnimeCollectionWithRelations(collection *anilist.AnimeCollectionWithRelations) {
	if !c.health.ShouldCache.Load() {
		return
	}

	if !c.health.ShouldCache.Load() || collection == nil || collection.MediaListCollection == nil {
		return
	}

	for _, list := range collection.MediaListCollection.Lists {
		if list != nil {
			for _, entry := range list.Entries {
				if entry != nil && entry.Media != nil {
					c.collectionMediaIDs.Set(entry.Media.ID, struct{}{})
				}
			}
		}
	}
	c.lastCollectionUpdate.Store(time.Now().UnixNano())
}

func (c *CacheLayer) updateCollectionTrackingFromMangaCollection(collection *anilist.MangaCollection) {
	if !c.health.ShouldCache.Load() {
		return
	}

	if !c.health.ShouldCache.Load() || collection == nil || collection.MediaListCollection == nil {
		return
	}

	for _, list := range collection.MediaListCollection.Lists {
		if list != nil {
			for _, entry := range list.Entries {
				if entry != nil && entry.Media != nil {
					c.collectionMediaIDs.Set(entry.Media.ID, struct{}{})
				}
			}
		}
	}
	c.lastCollectionUpdate.Store(time.Now().UnixNano())
}

// invalidateMediaCaches invalidates caches for a specific media ID
func (c *CacheLayer) invalidateMediaCaches(mediaID int) {
	if !c.health.ShouldCache.Load() {
		return
	}

	// Garceslab Anime (#226): no media cache write (setMediaPerm, boundedCacheSet) runs during
	// the invalidation, and every answer requested before it sees the new generation and is
	// skipped. Only cache file work is done under the lock (no request to AniList).
	c.mediaCacheMu.Lock()
	defer c.mediaCacheMu.Unlock()
	c.mediaCacheGen.Add(1)

	mediaIDStr := strconv.Itoa(mediaID)

	// Delete from all media-specific buckets
	for _, bucketName := range mediaBuckets {
		bucket := c.buckets[bucketName]
		if err := c.fileCacher.DeletePerm(bucket, mediaIDStr); err != nil {
			c.logger.Debug().Err(err).Str("bucket", bucketName).Int("mediaID", mediaID).Msg("anilist cache: Failed to invalidate cache entry")
		}
	}
}

// invalidateCollectionCaches invalidates all collection caches and custom queries
func (c *CacheLayer) invalidateCollectionCaches() {
	if !c.health.ShouldCache.Load() {
		return
	}

	collectionBuckets := []string{
		AnimeCollectionBucket,
		AnimeCollectionTagsBucket,
		AnimeCollectionRelationsBucket,
		MangaCollectionBucket,
		MangaCollectionTagsBucket,
		CustomQueryBucket,
	}

	for _, bucketName := range collectionBuckets {
		bucket := c.buckets[bucketName]
		if err := c.fileCacher.EmptyPerm(bucket); err != nil {
			c.logger.Warn().Err(err).Str("bucket", bucketName).Msg("anilist cache: Failed to invalidate collection cache")
		}
	}

	// Reset collection tracking
	c.collectionMediaIDs.Clear()
	c.lastCollectionUpdate.Store(0)
}

// extractBaseAnimeFromCollection attempts to extract BaseAnime data from cached anime collection
func (c *CacheLayer) extractBaseAnimeFromCollection(mediaID int) *anilist.BaseAnimeByID {
	// Try anime collection
	bucket := c.buckets[AnimeCollectionBucket]
	cacheKey := c.collectionCacheKey("collection")
	var animeCollection anilist.AnimeCollection
	found, err := c.fileCacher.GetPerm(bucket, cacheKey, &animeCollection)
	if err == nil && found && animeCollection.MediaListCollection != nil {
		for _, list := range animeCollection.MediaListCollection.Lists {
			if list != nil {
				for _, entry := range list.Entries {
					if entry != nil && entry.Media != nil && entry.Media.ID == mediaID {
						return &anilist.BaseAnimeByID{
							Media: entry.Media,
						}
					}
				}
			}
		}
	}

	// Try anime collection with relations
	relBucket := c.buckets[AnimeCollectionRelationsBucket]
	var animeCollectionRel anilist.AnimeCollectionWithRelations
	// Garceslab Anime (#184): the key it is cached under (it was looked up under the plain
	// collection's key, so this fallback never found anything).
	found, err = c.fileCacher.GetPerm(relBucket, c.collectionCacheKey("collection-relations"), &animeCollectionRel)
	if err == nil && found && animeCollectionRel.MediaListCollection != nil {
		for _, list := range animeCollectionRel.MediaListCollection.Lists {
			if list != nil {
				for _, entry := range list.Entries {
					if entry != nil && entry.Media != nil && entry.Media.ID == mediaID {
						return &anilist.BaseAnimeByID{
							Media: entry.Media.ToBaseAnime(),
						}
					}
				}
			}
		}
	}

	return nil
}

// extractBaseMangaFromCollection attempts to extract BaseManga data from cached manga collection
func (c *CacheLayer) extractBaseMangaFromCollection(mediaID int) *anilist.BaseMangaByID {
	if !c.health.ShouldCache.Load() {
		return nil
	}

	bucket := c.buckets[MangaCollectionBucket]
	cacheKey := c.collectionCacheKey("collection")
	var mangaCollection anilist.MangaCollection
	found, err := c.fileCacher.GetPerm(bucket, cacheKey, &mangaCollection)
	if err == nil && found && mangaCollection.MediaListCollection != nil {
		for _, list := range mangaCollection.MediaListCollection.Lists {
			if list != nil {
				for _, entry := range list.Entries {
					if entry != nil && entry.Media != nil && entry.Media.ID == mediaID {
						return &anilist.BaseMangaByID{
							Media: entry.Media,
						}
					}
				}
			}
		}
	}

	return nil
}

// networkFirstGetWithBoundedCache performs a network-first get operation with bounded caching for list/search results
func networkFirstGetWithBoundedCache[T any](c *CacheLayer, bucketName string, cacheKey string, networkFn func() (*T, error)) (*T, error) {
	bucket := c.buckets[bucketName]

	// Try network first if API is working
	if c.health.IsWorking.Load() {
		res, err := networkFn()
		c.checkAndUpdateWorkingState(err)

		if err == nil && res != nil {
			// Cache the successful result with bounded size
			c.goBackground(func() {
				// For list/search results, always apply bounded caching
				allData, err := filecache.GetAll[interface{}](c.fileCacher, filecache.NewBucket(bucket.Name(), 0))
				if err == nil && len(allData) >= maxNonCollectionCacheEntries {
					_ = c.fileCacher.DeletePermOldest(bucket)
				}

				if err := c.fileCacher.SetPerm(bucket, cacheKey, res); err != nil {
					c.logger.Warn().Err(err).Msg("anilist cache: Failed to cache bounded result")
				}
			})
			return res, nil
		}
	} else {
		// If API is not working, answer from the cache, then try it in the background to check
		// if it's back (the cache is read first, as in networkFirstGet).
		cached, cacheErr := getPermFallback[T](c, bucketName, cacheKey, "anilist cache: Serving bounded result from cache")
		c.goBackground(func() {
			res, err := networkFn()
			c.checkAndUpdateWorkingState(err)
			if err == nil && res != nil {
				// Cache the result for future use with bounded size
				allData, err := filecache.GetAll[interface{}](c.fileCacher, filecache.NewBucket(bucket.Name(), 0))
				if err == nil && len(allData) >= maxNonCollectionCacheEntries {
					_ = c.fileCacher.DeletePermOldest(bucket)
				}

				if err := c.fileCacher.SetPerm(bucket, cacheKey, res); err != nil {
					c.logger.Warn().Err(err).Msg("anilist cache: Failed to cache background bounded result")
				}
			}
		})
		return cached, cacheErr
	}

	// Fall back to cache
	return getPermFallback[T](c, bucketName, cacheKey, "anilist cache: Serving bounded result from cache")
}

func (c *CacheLayer) AnimeCollection(ctx context.Context, userName *string, interceptors ...clientv2.RequestInterceptor) (*anilist.AnimeCollection, error) {
	c.rememberCollectionUser(userName)
	cacheKey := c.generateCacheKey("collection", userName) // per user (#185)
	res, err := networkFirstGet(c, AnimeCollectionBucket, cacheKey, func() (*anilist.AnimeCollection, error) {
		return c.anilistClientRef.Get().AnimeCollection(ctx, userName, interceptors...)
	})

	if err == nil && res != nil && c.applyQueuedUpdatesToAnimeCollection(res) {
		if err := c.fileCacher.SetPerm(c.buckets[AnimeCollectionBucket], cacheKey, res); err != nil {
			c.logger.Warn().Err(err).Msg("anilist cache: Failed to apply queued updates to anime collection cache")
		}
	}

	// Update collection tracking with the fetched data
	if err == nil && res != nil {
		// Garceslab Anime (#181): read the media ids before returning. The caller owns res and
		// changes it (the platform merges custom sources and removes custom lists); a background
		// goroutine reading it was a data race.
		c.updateCollectionTrackingFromAnimeCollection(res)
	}

	return res, err
}

func (c *CacheLayer) AnimeCollectionTags(ctx context.Context, userName *string, interceptors ...clientv2.RequestInterceptor) (*anilist.AnimeCollectionTags, error) {
	cacheKey := c.generateCacheKey("collection-tags", userName)
	return networkFirstGet(c, AnimeCollectionTagsBucket, cacheKey, func() (*anilist.AnimeCollectionTags, error) {
		return c.anilistClientRef.Get().AnimeCollectionTags(ctx, userName, interceptors...)
	})
}

func (c *CacheLayer) AnimeCollectionWithRelations(ctx context.Context, userName *string, interceptors ...clientv2.RequestInterceptor) (*anilist.AnimeCollectionWithRelations, error) {
	c.rememberCollectionUser(userName)
	cacheKey := c.generateCacheKey("collection-relations", userName) // per user (#185)
	res, err := networkFirstGet(c, AnimeCollectionRelationsBucket, cacheKey, func() (*anilist.AnimeCollectionWithRelations, error) {
		return c.anilistClientRef.Get().AnimeCollectionWithRelations(ctx, userName, interceptors...)
	})

	// Update collection tracking with the fetched data
	if err == nil && res != nil {
		// Garceslab Anime (#181): read the media ids before returning. The caller owns res and
		// changes it (the platform merges custom sources and removes custom lists); a background
		// goroutine reading it was a data race.
		c.updateCollectionTrackingFromAnimeCollectionWithRelations(res)
	}

	return res, err
}

func (c *CacheLayer) BaseAnimeByMalID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.BaseAnimeByMalID, error) {
	if id == nil {
		return c.anilistClientRef.Get().BaseAnimeByMalID(ctx, id, interceptors...)
	}

	cacheKey := c.generateCacheKey("mal", id)
	return networkFirstGet(c, BaseAnimeMalBucket, cacheKey, func() (*anilist.BaseAnimeByMalID, error) {
		return c.anilistClientRef.Get().BaseAnimeByMalID(ctx, id, interceptors...)
	})
}

func (c *CacheLayer) BaseAnimeByID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.BaseAnimeByID, error) {
	if id == nil {
		return c.anilistClientRef.Get().BaseAnimeByID(ctx, id, interceptors...)
	}

	cacheKey := c.generateCacheKey(id)
	res, fetch, err := networkFirstGetMedia(c, BaseAnimeBucket, cacheKey, func() (*anilist.BaseAnimeByID, error) {
		return c.anilistClientRef.Get().BaseAnimeByID(ctx, id, interceptors...)
	})

	// If network and direct cache failed, try to extract from collection cache
	if err != nil {
		if collectionResult := c.extractBaseAnimeFromCollection(*id); collectionResult != nil {
			c.logger.Debug().Int("mediaID", *id).Msg("anilist cache: Extracted BaseAnime from collection cache")
			return collectionResult, nil
		}
	}

	// If successful, update bounded cache for non-collection media. Garceslab Anime (#226):
	// only an answer from AniList; one read from the cache is already there, and written back in
	// the background it could replace a fresher copy.
	if err == nil && res != nil && fetch.fetched {
		c.goBackground(func() {
			if err := c.boundedCacheSet(fetch.gen, BaseAnimeBucket, cacheKey, res, *id); err != nil {
				c.logger.Warn().Err(err).Msg("anilist cache: Failed to update bounded cache")
			}
		})
	}

	return res, err
}

func (c *CacheLayer) SearchBaseAnimeByIds(ctx context.Context, ids []*int, page *int, perPage *int, status []*anilist.MediaStatus, inCollection *bool, sort []*anilist.MediaSort, season *anilist.MediaSeason, year *int, genre *string, format *anilist.MediaFormat, interceptors ...clientv2.RequestInterceptor) (*anilist.SearchBaseAnimeByIds, error) {
	cacheKey := c.generateCacheKey(ids, page, perPage, status, inCollection, sort, season, year, genre, format)
	return networkFirstGetWithBoundedCache(c, SearchBaseAnimeByIdsBucket, cacheKey, func() (*anilist.SearchBaseAnimeByIds, error) {
		return c.anilistClientRef.Get().SearchBaseAnimeByIds(ctx, ids, page, perPage, status, inCollection, sort, season, year, genre, format, interceptors...)
	})
}

func (c *CacheLayer) CompleteAnimeByID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.CompleteAnimeByID, error) {
	if id == nil {
		return c.anilistClientRef.Get().CompleteAnimeByID(ctx, id, interceptors...)
	}

	cacheKey := c.generateCacheKey(id)
	res, fetch, err := networkFirstGetMedia(c, CompleteAnimeBucket, cacheKey, func() (*anilist.CompleteAnimeByID, error) {
		return c.anilistClientRef.Get().CompleteAnimeByID(ctx, id, interceptors...)
	})

	// If successful, update bounded cache for non-collection media. Garceslab Anime (#226):
	// only an answer from AniList; one read from the cache is already there, and written back in
	// the background it could replace a fresher copy.
	if err == nil && res != nil && fetch.fetched {
		c.goBackground(func() {
			if err := c.boundedCacheSet(fetch.gen, CompleteAnimeBucket, cacheKey, res, *id); err != nil {
				c.logger.Warn().Err(err).Msg("anilist cache: failed to update bounded cache")
			}
		})
	}

	return res, err
}

func (c *CacheLayer) AnimeDetailsByID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.AnimeDetailsByID, error) {
	if id == nil {
		return c.anilistClientRef.Get().AnimeDetailsByID(ctx, id, interceptors...)
	}

	cacheKey := c.generateCacheKey(id)
	res, fetch, err := networkFirstGetMedia(c, AnimeDetailsBucket, cacheKey, func() (*anilist.AnimeDetailsByID, error) {
		return c.anilistClientRef.Get().AnimeDetailsByID(ctx, id, interceptors...)
	})

	// If successful, update bounded cache for non-collection media. Garceslab Anime (#226):
	// only an answer from AniList; one read from the cache is already there, and written back in
	// the background it could replace a fresher copy.
	if err == nil && res != nil && fetch.fetched {
		c.goBackground(func() {
			if err := c.boundedCacheSet(fetch.gen, AnimeDetailsBucket, cacheKey, res, *id); err != nil {
				c.logger.Warn().Err(err).Msg("anilist cache: failed to update bounded cache")
			}
		})
	}

	return res, err
}

func (c *CacheLayer) ListAnime(ctx context.Context, page *int, search *string, perPage *int, sort []*anilist.MediaSort, status []*anilist.MediaStatus, genres []*string, tags []*string, averageScoreGreater *int, season *anilist.MediaSeason, seasonYear *int, format *anilist.MediaFormat, isAdult *bool, interceptors ...clientv2.RequestInterceptor) (*anilist.ListAnime, error) {
	// Garceslab Anime (#186): the tags are part of the key (they were left out, so a search with
	// other tags got this one's cached answer while AniList was down).
	cacheKey := c.generateCacheKey(page, search, perPage, sort, status, genres, tags, averageScoreGreater, season, seasonYear, format, isAdult)
	return networkFirstGetWithBoundedCache(c, ListAnimeBucket, cacheKey, func() (*anilist.ListAnime, error) {
		return c.anilistClientRef.Get().ListAnime(ctx, page, search, perPage, sort, status, genres, tags, averageScoreGreater, season, seasonYear, format, isAdult, interceptors...)
	})
}

func (c *CacheLayer) ListRecentAnime(ctx context.Context, page *int, perPage *int, airingAtGreater *int, airingAtLesser *int, notYetAired *bool, interceptors ...clientv2.RequestInterceptor) (*anilist.ListRecentAnime, error) {
	// devnote: don't include airingAt params since they're unique for each requests, just return from the other params
	cacheKey := c.generateCacheKey(page, perPage, notYetAired)
	return networkFirstGetWithBoundedCache(c, ListRecentAnimeBucket, cacheKey, func() (*anilist.ListRecentAnime, error) {
		return c.anilistClientRef.Get().ListRecentAnime(ctx, page, perPage, airingAtGreater, airingAtLesser, notYetAired, interceptors...)
	})
}

func (c *CacheLayer) UpdateMediaListEntry(ctx context.Context, mediaID *int, status *anilist.MediaListStatus, scoreRaw *int, progress *int, startedAt *anilist.FuzzyDateInput, completedAt *anilist.FuzzyDateInput, interceptors ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntry, error) {
	// Mutations require the API to be working
	if !c.health.IsWorking.Load() {
		entryID, err := c.queueMediaListEntryUpdate(mediaID, status, scoreRaw, progress, startedAt, completedAt)
		if err != nil {
			return nil, err
		}
		return &anilist.UpdateMediaListEntry{SaveMediaListEntry: &anilist.UpdateMediaListEntry_SaveMediaListEntry{ID: entryID}}, nil
	}

	res, err := c.sendMediaListEntryUpdate(ctx, mediaID, status, scoreRaw, progress, startedAt, completedAt, interceptors...)
	c.checkAndUpdateWorkingState(err)
	if err != nil && c.shouldQueueMediaListUpdate(err) {
		entryID, queueErr := c.queueMediaListEntryUpdate(mediaID, status, scoreRaw, progress, startedAt, completedAt)
		if queueErr != nil {
			return nil, queueErr
		}
		return &anilist.UpdateMediaListEntry{SaveMediaListEntry: &anilist.UpdateMediaListEntry_SaveMediaListEntry{ID: entryID}}, nil
	}

	// Invalidate relevant caches on successful mutation
	if err == nil && mediaID != nil {
		c.invalidateMediaCaches(*mediaID)
		c.invalidateCollectionCaches()
	}

	return res, err
}

func (c *CacheLayer) UpdateMediaListEntryProgress(ctx context.Context, mediaID *int, progress *int, status *anilist.MediaListStatus, interceptors ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntryProgress, error) {
	// Mutations require the API to be working
	if !c.health.IsWorking.Load() {
		entryID, err := c.queueMediaListEntryProgressUpdate(mediaID, progress, status)
		if err != nil {
			return nil, err
		}
		return &anilist.UpdateMediaListEntryProgress{SaveMediaListEntry: &anilist.UpdateMediaListEntryProgress_SaveMediaListEntry{ID: entryID}}, nil
	}

	res, err := c.sendMediaListEntryProgressUpdate(ctx, mediaID, progress, status, interceptors...)
	c.checkAndUpdateWorkingState(err)
	if err != nil && c.shouldQueueMediaListUpdate(err) {
		entryID, queueErr := c.queueMediaListEntryProgressUpdate(mediaID, progress, status)
		if queueErr != nil {
			return nil, queueErr
		}
		return &anilist.UpdateMediaListEntryProgress{SaveMediaListEntry: &anilist.UpdateMediaListEntryProgress_SaveMediaListEntry{ID: entryID}}, nil
	}

	// Invalidate relevant caches on successful mutation
	if err == nil && mediaID != nil {
		c.invalidateMediaCaches(*mediaID)
		c.invalidateCollectionCaches()
	}

	return res, err
}

func (c *CacheLayer) UpdateMediaListEntryRepeat(ctx context.Context, mediaID *int, repeat *int, interceptors ...clientv2.RequestInterceptor) (*anilist.UpdateMediaListEntryRepeat, error) {
	// Mutations require the API to be working
	if !c.health.IsWorking.Load() {
		return nil, fmt.Errorf("anilist cache: API client is not working, mutation operations are not available")
	}

	res, err := c.anilistClientRef.Get().UpdateMediaListEntryRepeat(ctx, mediaID, repeat, interceptors...)
	c.checkAndUpdateWorkingState(err)

	// Invalidate relevant caches on successful mutation
	if err == nil && mediaID != nil {
		c.invalidateMediaCaches(*mediaID)
		c.invalidateCollectionCaches()
	}

	return res, err
}

func (c *CacheLayer) DeleteEntry(ctx context.Context, mediaListEntryID *int, interceptors ...clientv2.RequestInterceptor) (*anilist.DeleteEntry, error) {
	// Mutations require the API to be working
	if !c.health.IsWorking.Load() {
		return nil, fmt.Errorf("anilist cache: API client is not working, mutation operations are not available")
	}

	res, err := c.anilistClientRef.Get().DeleteEntry(ctx, mediaListEntryID, interceptors...)
	c.checkAndUpdateWorkingState(err)

	// Invalidate collection caches on successful deletion
	if err == nil {
		c.invalidateCollectionCaches()
	}

	return res, err
}

func (c *CacheLayer) MangaCollection(ctx context.Context, userName *string, interceptors ...clientv2.RequestInterceptor) (*anilist.MangaCollection, error) {
	c.rememberCollectionUser(userName)
	cacheKey := c.generateCacheKey("collection", userName) // per user (#185)
	res, err := networkFirstGet(c, MangaCollectionBucket, cacheKey, func() (*anilist.MangaCollection, error) {
		return c.anilistClientRef.Get().MangaCollection(ctx, userName, interceptors...)
	})

	if err == nil && res != nil && c.applyQueuedUpdatesToMangaCollection(res) {
		if err := c.fileCacher.SetPerm(c.buckets[MangaCollectionBucket], cacheKey, res); err != nil {
			c.logger.Warn().Err(err).Msg("anilist cache: Failed to apply queued updates to manga collection cache")
		}
	}

	// Update collection tracking with the fetched data
	if err == nil && res != nil {
		// Garceslab Anime (#181): read the media ids before returning. The caller owns res and
		// changes it (the platform merges custom sources and removes custom lists); a background
		// goroutine reading it was a data race.
		c.updateCollectionTrackingFromMangaCollection(res)
	}

	return res, err
}

func (c *CacheLayer) MangaCollectionTags(ctx context.Context, userName *string, interceptors ...clientv2.RequestInterceptor) (*anilist.MangaCollectionTags, error) {
	cacheKey := c.generateCacheKey("collection-tags", userName)
	return networkFirstGet(c, MangaCollectionTagsBucket, cacheKey, func() (*anilist.MangaCollectionTags, error) {
		return c.anilistClientRef.Get().MangaCollectionTags(ctx, userName, interceptors...)
	})
}

func (c *CacheLayer) SearchBaseManga(ctx context.Context, page *int, perPage *int, sort []*anilist.MediaSort, search *string, status []*anilist.MediaStatus, interceptors ...clientv2.RequestInterceptor) (*anilist.SearchBaseManga, error) {
	cacheKey := c.generateCacheKey(page, perPage, sort, search, status)
	return networkFirstGetWithBoundedCache(c, SearchBaseMangaBucket, cacheKey, func() (*anilist.SearchBaseManga, error) {
		return c.anilistClientRef.Get().SearchBaseManga(ctx, page, perPage, sort, search, status, interceptors...)
	})
}

func (c *CacheLayer) BaseMangaByID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.BaseMangaByID, error) {
	if id == nil {
		return c.anilistClientRef.Get().BaseMangaByID(ctx, id, interceptors...)
	}

	cacheKey := c.generateCacheKey(id)
	res, fetch, err := networkFirstGetMedia(c, BaseMangaBucket, cacheKey, func() (*anilist.BaseMangaByID, error) {
		return c.anilistClientRef.Get().BaseMangaByID(ctx, id, interceptors...)
	})

	// If network and direct cache failed, try to extract from collection cache
	if err != nil {
		if collectionResult := c.extractBaseMangaFromCollection(*id); collectionResult != nil {
			c.logger.Debug().Int("mediaID", *id).Msg("anilist cache: Extracted BaseManga from collection cache")
			return collectionResult, nil
		}
	}

	// If successful, update bounded cache for non-collection media. Garceslab Anime (#226):
	// only an answer from AniList; one read from the cache is already there, and written back in
	// the background it could replace a fresher copy.
	if err == nil && res != nil && fetch.fetched {
		c.goBackground(func() {
			if err := c.boundedCacheSet(fetch.gen, BaseMangaBucket, cacheKey, res, *id); err != nil {
				c.logger.Warn().Err(err).Msg("anilist cache: Failed to update bounded cache")
			}
		})
	}

	return res, err
}

func (c *CacheLayer) MangaDetailsByID(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.MangaDetailsByID, error) {
	if id == nil {
		return c.anilistClientRef.Get().MangaDetailsByID(ctx, id, interceptors...)
	}

	cacheKey := c.generateCacheKey(id)
	res, fetch, err := networkFirstGetMedia(c, MangaDetailsBucket, cacheKey, func() (*anilist.MangaDetailsByID, error) {
		return c.anilistClientRef.Get().MangaDetailsByID(ctx, id, interceptors...)
	})

	// If successful, update bounded cache for non-collection media. Garceslab Anime (#226):
	// only an answer from AniList; one read from the cache is already there, and written back in
	// the background it could replace a fresher copy.
	if err == nil && res != nil && fetch.fetched {
		c.goBackground(func() {
			if err := c.boundedCacheSet(fetch.gen, MangaDetailsBucket, cacheKey, res, *id); err != nil {
				c.logger.Warn().Err(err).Msg("anilist cache: failed to update bounded cache")
			}
		})
	}

	return res, err
}

func (c *CacheLayer) ListManga(ctx context.Context, page *int, search *string, perPage *int, sort []*anilist.MediaSort, status []*anilist.MediaStatus, genres []*string, tags []*string, averageScoreGreater *int, startDateGreater *string, startDateLesser *string, format *anilist.MediaFormat, countryOfOrigin *string, isAdult *bool, interceptors ...clientv2.RequestInterceptor) (*anilist.ListManga, error) {
	cacheKey := c.generateCacheKey(page, search, perPage, sort, status, genres, tags, averageScoreGreater, startDateGreater, startDateLesser, format, countryOfOrigin, isAdult)
	return networkFirstGetWithBoundedCache(c, ListMangaBucket, cacheKey, func() (*anilist.ListManga, error) {
		return c.anilistClientRef.Get().ListManga(ctx, page, search, perPage, sort, status, genres, tags, averageScoreGreater, startDateGreater, startDateLesser, format, countryOfOrigin, isAdult, interceptors...)
	})
}

func (c *CacheLayer) ViewerStats(ctx context.Context, interceptors ...clientv2.RequestInterceptor) (*anilist.ViewerStats, error) {
	cacheKey := "stats"
	return networkFirstGet(c, ViewerStatsBucket, cacheKey, func() (*anilist.ViewerStats, error) {
		return c.anilistClientRef.Get().ViewerStats(ctx, interceptors...)
	})
}

func (c *CacheLayer) StudioDetails(ctx context.Context, id *int, interceptors ...clientv2.RequestInterceptor) (*anilist.StudioDetails, error) {
	if id == nil {
		return c.anilistClientRef.Get().StudioDetails(ctx, id, interceptors...)
	}

	cacheKey := c.generateCacheKey(id)
	return networkFirstGet(c, StudioDetailsBucket, cacheKey, func() (*anilist.StudioDetails, error) {
		return c.anilistClientRef.Get().StudioDetails(ctx, id, interceptors...)
	})
}

func (c *CacheLayer) GetViewer(ctx context.Context, interceptors ...clientv2.RequestInterceptor) (*anilist.GetViewer, error) {
	cacheKey := "viewer"
	return networkFirstGet(c, ViewerBucket, cacheKey, func() (*anilist.GetViewer, error) {
		return c.anilistClientRef.Get().GetViewer(ctx, interceptors...)
	})
}

func (c *CacheLayer) AnimeAiringSchedule(ctx context.Context, ids []*int, season *anilist.MediaSeason, seasonYear *int, previousSeason *anilist.MediaSeason, previousSeasonYear *int, nextSeason *anilist.MediaSeason, nextSeasonYear *int, interceptors ...clientv2.RequestInterceptor) (*anilist.AnimeAiringSchedule, error) {
	cacheKey := c.generateCacheKey(ids, season, seasonYear, previousSeason, previousSeasonYear, nextSeason, nextSeasonYear)
	return networkFirstGet(c, AnimeAiringScheduleBucket, cacheKey, func() (*anilist.AnimeAiringSchedule, error) {
		return c.anilistClientRef.Get().AnimeAiringSchedule(ctx, ids, season, seasonYear, previousSeason, previousSeasonYear, nextSeason, nextSeasonYear, interceptors...)
	})
}

func (c *CacheLayer) AnimeAiringScheduleRaw(ctx context.Context, ids []*int, interceptors ...clientv2.RequestInterceptor) (*anilist.AnimeAiringScheduleRaw, error) {
	cacheKey := c.generateCacheKey(ids)
	return networkFirstGet(c, AnimeAiringScheduleRawBucket, cacheKey, func() (*anilist.AnimeAiringScheduleRaw, error) {
		return c.anilistClientRef.Get().AnimeAiringScheduleRaw(ctx, ids, interceptors...)
	})
}
