# The theme and filler caches no longer hand out stale or shared data (#356)

Date: 2026-12
Files: `internal/modules/settings/infrastructure/sqlite/theme.go`, `internal/modules/settings/infrastructure/sqlite/settings.go`, `internal/modules/settings/infrastructure/sqlite/test_hooks.go`, `internal/modules/catalog/infrastructure/sqlite/media_filler.go`, `internal/catalog/fillermanager/fillermanager.go`, `internal/database/db/parts.go`

## 2026-12 (cache races, #356)

- **A theme read during a save no longer caches the old theme** (Seanime code,
  `internal/modules/settings/infrastructure/sqlite/theme.go`): `GetTheme` and `GetThemeCopy`
  read the theme (or built the copy), then stored it in the cache. A save that finished in
  between was overwritten, so the old theme was served until the next save. Every save now bumps
  a generation under a lock together with its cache update, and a read stores only if the
  generation did not change since it started. Regression tests:
  `TestThemeReadDuringSaveDoesNotCacheTheOldTheme` and
  `TestThemeCopyReadDuringSaveDoesNotCacheTheOldTheme` in
  `internal/database/db/theme_filler_cache_356_test.go` (a test hook pauses the read before it
  caches). Two theme saves in flight also wrote the database in one order and the cache in the
  other, and the cache held the caller's own theme: `UpsertTheme` now holds a save lock across
  the write and the cache update, and caches a copy. Regression tests:
  `TestConcurrentThemeSavesLeaveTheCacheEqualToTheDatabase` and
  `TestThemeCacheKeepsItsOwnCopyOfASavedTheme`.
- **The filler cache hands out copies** (Seanime code,
  `internal/modules/catalog/infrastructure/sqlite/media_filler.go`,
  `internal/catalog/fillermanager/fillermanager.go`): `GetCachedMediaFillers` and
  `GetMediaFillerItem` returned the cached map and items, and `RefetchFillerData` changed them
  while `GetFillerEpisodes` and `IsEpisodeFiller` read them. They now return copies that share
  nothing with the cache, nothing changes a cached value, and `SaveCachedMediaFillerItems`
  (which saved what callers had edited in the cache) became `SaveMediaFillerItems(items)`, which
  saves the items it is given and empties the cache. `RefetchFillerData` changes its own copies.
  Regression tests: `TestMediaFillersAreCopiesNobodySharesWithTheCache` and
  `TestRefetchFillerDataWhileEpisodesAreRead` (`-race`) in
  `internal/database/db/theme_filler_cache_356_test.go` and
  `internal/catalog/fillermanager/refetch_356_test.go`.
