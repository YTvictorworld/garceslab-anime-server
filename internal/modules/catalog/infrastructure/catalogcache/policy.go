package catalogcache

import "time"

// The kinds of catalog answers the cache keeps (the "bucket" column of catalog_cache). Each has
// its own time to live (DefaultPolicy).
const (
	BucketBaseAnime        = "base-anime"
	BucketBaseAnimeMal     = "base-anime-mal"
	BucketCompleteAnime    = "complete-anime"
	BucketAnimeDetails     = "anime-details"
	BucketBaseManga        = "base-manga"
	BucketMangaDetails     = "manga-details"
	BucketStudio           = "studio-details"
	BucketListAnime        = "list-anime"
	BucketListManga        = "list-manga"
	BucketSearchManga      = "search-base-manga"
	BucketSearchAnimeByIds = "search-base-anime-by-ids"
	BucketSchedule         = "anime-airing-schedule"
	BucketScheduleRaw      = "anime-airing-schedule-raw"
	BucketRecentAnime      = "list-recent-anime"
)

// Policy is how long the cache keeps each kind of answer, and how big it may grow. Every number
// is here so it is easy to tune.
type Policy struct {
	// TTL is how long an answer of each bucket is served without asking AniList again. A bucket
	// missing here gets DefaultTTL.
	TTL map[string]time.Duration
	// DefaultTTL is the time to live of a bucket missing from TTL.
	DefaultTTL time.Duration
	// AiringMargin: an anime that is airing expires at most this long after its next episode
	// airs (so "episode N aired" shows up soon even with a long TTL).
	AiringMargin time.Duration
	// StaleFor is how long an expired answer stays in catalog-cache.db after it expired. It is
	// served only when AniList fails ("AniList is down" fallback); the cleanup deletes it after.
	StaleFor time.Duration
	// FetchTimeout bounds one AniList request made for the cache. The request runs without the
	// caller's cancellation (other callers may wait for it), so without a bound a hung AniList
	// would keep it, and every identical read joining it, waiting forever. It is longer than one
	// rate-limit wait (the client waits AniList's Retry-After, often 60 s, plus 1 s), so a normal
	// 429 completes; reaching it is not reported as an AniList failure.
	FetchTimeout time.Duration
	// MemoryEntries is the size of the in-memory LRU (L1).
	MemoryEntries int
	// MaxDiskBytes bounds the JSON kept in catalog-cache.db (L2): above it, the cleanup deletes
	// the least recently used answers.
	MaxDiskBytes int64
	// CleanupEvery is how often the cleanup runs (and the stats are logged).
	CleanupEvery time.Duration
	// HitFlushEvery is how often the hit counters of answers served from memory are written to
	// catalog-cache.db (they are counted in memory, so a memory hit doesn't write to disk).
	HitFlushEvery time.Duration
}

// DefaultPolicy is the policy of the server (PR description: "TTLs").
//
//   - details, relations, characters, staff, studios: 24 h (they rarely change);
//   - a single anime or manga (base, complete, by MAL id): 12 h, but an airing anime expires a
//     few minutes after its next episode airs;
//   - searches and lists (browse, search, by ids): 1 h;
//   - airing schedules and "recently aired": 15 min.
func DefaultPolicy() Policy {
	return Policy{
		TTL: map[string]time.Duration{
			BucketAnimeDetails:     24 * time.Hour,
			BucketMangaDetails:     24 * time.Hour,
			BucketStudio:           24 * time.Hour,
			BucketBaseAnime:        12 * time.Hour,
			BucketBaseAnimeMal:     12 * time.Hour,
			BucketCompleteAnime:    12 * time.Hour,
			BucketBaseManga:        12 * time.Hour,
			BucketListAnime:        time.Hour,
			BucketListManga:        time.Hour,
			BucketSearchManga:      time.Hour,
			BucketSearchAnimeByIds: time.Hour,
			BucketSchedule:         15 * time.Minute,
			BucketScheduleRaw:      15 * time.Minute,
			BucketRecentAnime:      15 * time.Minute,
		},
		DefaultTTL:    time.Hour,
		AiringMargin:  5 * time.Minute,
		StaleFor:      7 * 24 * time.Hour,
		FetchTimeout:  90 * time.Second,
		MemoryEntries: 500,
		MaxDiskBytes:  200 << 20, // 200 MiB
		CleanupEvery:  time.Hour,
		HitFlushEvery: time.Minute,
	}
}

// ttl returns the time to live of bucket.
func (p Policy) ttl(bucket string) time.Duration {
	if d, ok := p.TTL[bucket]; ok {
		return d
	}
	return p.DefaultTTL
}
