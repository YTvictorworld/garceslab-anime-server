# Data race: AniList cache collection tracking (#60)

Date: 2026-12
Files: `internal/platforms/shared_platform/cachelayer.go`

## 2026-12 (data race: AniList cache collection tracking, #60)

- **AniList cache layer** (`internal/platforms/shared_platform/cachelayer.go`): the "collection
  last fetched" time was a plain `time.Time` written by the tracking goroutines started after
  each collection fetch and by the cache invalidation of every list or progress update (a data
  race). It is now an `atomic.Int64` (Unix nanoseconds, 0 = never) read through
  `lastCollectionUpdateTime()`. Test: `cachelayer_race_test.go`.
