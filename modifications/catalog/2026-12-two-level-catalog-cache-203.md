# AniList answers come from a local cache first, in memory and in catalog-cache.db (#203)

Date: 2026-12
Files: `internal/modules/catalog/infrastructure/catalogcache/`, `internal/modules/catalog/contracts/anilist/catalog_cache.go`, `internal/modules/catalog/module.go`, `internal/catalog/anilistcache/health.go`, `internal/catalog/anilistcache/cachelayer.go`, `internal/catalog/anilist_platform/anilist_platform.go`, `internal/core/app.go`, `internal/core/config.go`, `internal/host/legacy.go`, `internal/host/run.go`, `internal/host/module.go`, `internal/host/modules.go`, `internal/archtest/table_owners.txt`, `docs/features/catalog-cache.md`

## 2026-12 (two-level catalog cache, #203)

- **Cache first for catalog data** (`internal/modules/catalog/infrastructure/catalogcache`):
  Seanime's AniList cache layer asked AniList for every read and used its files only while
  AniList was down, so every page visit cost AniList requests. Catalog reads (an anime or a
  manga, details, relations, studios, searches, schedules) are now answered from a 500-entry
  memory LRU, then from the `catalog_cache` table of `catalog-cache.db` (its own file in the data
  folder, WAL), then from AniList, with a time to live per kind (details 24 h, a single anime
  12 h or until its next episode airs, searches 1 h, schedules 15 min). Identical requests in
  flight are one AniList call (with a 90 s deadline, canceled when the server stops, not counted as an AniList failure); when
  AniList fails, an answer that expired less than 7 days ago is served. A cleanup removes older
  answers and keeps the file under 200 MiB. The table has a schema version
  (`PRAGMA user_version`) and is created again if the file is deleted while the server runs.
- **Per-user data unchanged** (`internal/catalog/anilistcache`): the user's lists, viewer,
  stats, list changes and their queue, and raw queries still go through the network-first cache
  layer. `NewCacheLayer` hands out the catalog cache's client in front of the layer when the
  process-wide `Health` has one (`UseCatalogCache`, set by `core.NewApp` from
  `ConfigOptions.CatalogCache`, which `internal/host` fills with the catalog module's
  `OpenCache`). Without it (`mobile/`), everything is network first, as before.
- **The old catalog files** of the file cache are no longer read or written, and are left on
  disk (small, and usable again by an older version).
- **Tests:** the catalog cache's tests in its folder; `TestCharCacheLayerBehindTheCatalogCache`
  (`internal/catalog/anilistcache`); the platform characterization tests build the platform with
  the catalog cache, as the app does. See `../../docs/features/catalog-cache.md`.
