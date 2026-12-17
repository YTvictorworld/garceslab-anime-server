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
- **A list change and a cache write of a media read** (`networkFirstGetMedia`, `setMediaPerm`,
  `boundedCacheSet`, `invalidateMediaCaches`): a read of a single media (`BaseAnimeByID`,
  `CompleteAnimeByID`, `AnimeDetailsByID`, `BaseMangaByID`, `MangaDetailsByID`) writes AniList's
  answer to the cache, then again to the bounded cache in the background. When a list change
  invalidated that media while the request was in flight, or before the background write ran,
  the late write put the stale copy back, and it was served while AniList was marked down. With
  AniList marked down, the background request that checks whether it is back did the same.
  Now:
  - the read takes the generation (`mediaCacheGen`) **before** it sends its request;
  - `invalidateMediaCaches` bumps it and deletes the entries while it holds `mediaCacheMu`;
  - every write of the answer to those caches (the network-first write, the AniList-down
    background write and the bounded write) holds `mediaCacheMu` (read lock) and is skipped
    when the generation changed.

  Guarantee: once `invalidateMediaCaches` returns, no answer whose request was sent before it
  is in those caches, and none is written later. (The generation is shared by all media, so an
  invalidation also drops the in-flight writes of other media; they are cached by the next
  read.) `mediaCacheMu` is never held across a request to AniList, and nothing takes it again
  while holding it. Covered by `TestMediaReadInFlightDuringListChangeIsNotCached` and
  `TestMediaProbeInFlightDuringInvalidationIsNotCached` (through `BaseAnimeByID`, with a fake
  client that holds the request until the test has invalidated) and
  `TestBoundedCacheWriteAfterInvalidationIsSkipped`.
- **A copy read from the cache written back** (`BaseAnimeByID` and the other media reads): with
  AniList marked down, the read scheduled the bounded write with the copy it had just read from
  the cache, which could replace the fresher copy of the background request. Only an answer
  from AniList is written now (`TestMediaReadFromCacheIsNotWrittenBack`).
- **Test only:** `TestCharCacheLayerNetworkFirst` waits for the background request of its
  "nothing cached" read to fail while AniList is still marked down; run after, it marked AniList
  working before the next read.
