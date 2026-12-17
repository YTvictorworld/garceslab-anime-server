# While AniList is down, a tag search no longer shows another search's results (#186)

Date: 2026-12
Files: `internal/catalog/anilistcache/cachelayer.go`, `internal/catalog/anilistcache/cachelayer_characterization_test.go`, `docs/development/testing.md`

## 2026-12 (tags in the cached anime search key, #186)

- **AniList cache** (`CacheLayer.ListAnime` in `internal/catalog/anilistcache/cachelayer.go`):
  the key of the cached anime search left out the tags, so while AniList was unreachable a
  search filtered by tags could get the cached answer of an earlier search with other tags (same
  text, page and other filters). The tags are now part of the key, as in the manga search.
  Answers cached before the upgrade are under the old key and are no longer found (a short,
  bounded cache of the last 10 searches). Regression test: `TestCharCacheLayerListResults`. See
  `../../docs/development/testing.md`.
