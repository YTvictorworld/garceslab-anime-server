# The AniList cache answers and writes in a fixed order (#226)

Date: 2026-12
Files: `internal/catalog/anilistcache/cachelayer.go`, `internal/catalog/anilistcache/cachelayer_characterization_test.go`

## 2026-12 (the AniList cache answers and writes in a fixed order, #226)

Found while checking PR #226: `TestCharCacheLayerNetworkFirst` and `TestCharCacheLayerMutations`
failed now and then (on `main` too). Both were real ordering races in the cache layer.

- **AniList marked down** (`networkFirstGet`, `networkFirstGetWithBoundedCache`): the read
  started the background request that checks whether AniList is back, then read the cache. When
  that request answered first, the caller got the fresh copy instead of the cached one. The cache
  is now read before the background request starts, so the caller always gets the cached copy.
- **A list change and a background cache write** (`boundedCacheSet`, `invalidateMediaCaches`):
  reading a media writes it to the bounded cache in the background. When a list change
  invalidated that media's caches first, the late write put the stale copy back. The
  invalidation now bumps a generation under a lock, and a write of data fetched before it is
  skipped. Covered by `TestBoundedCacheWriteAfterInvalidationIsSkipped`.
- **Test only:** `TestCharCacheLayerNetworkFirst` waits for the background request of its
  "nothing cached" read to fail while AniList is still marked down; run after, it marked AniList
  working before the next read.
