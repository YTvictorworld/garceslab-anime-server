# The settings in use are read safely while a save replaces them (#318)

Date: 2026-12
Files: `internal/core/app.go`, `internal/core/settings_refs.go`, `internal/core/modules.go`, `internal/core/watcher.go`, `internal/cron/refresh_anilist.go`, `internal/handlers/anilist.go`, `internal/handlers/anime_collection.go`, `internal/handlers/anime_entries.go`, `internal/handlers/debrid.go`, `internal/handlers/manga.go`, `internal/handlers/mediastream.go`, `internal/handlers/releases.go`, `internal/handlers/status.go`, `internal/handlers/strict_security.go`, `internal/handlers/torrent_search.go`, `docs/development/testing.md`

## 2026-12 (settings in use, #318)

- **A request during a settings save reads a whole value** (Seanime code, `internal/core`): the
  app settings (`App.Settings`) and the transcoding, torrent streaming and debrid settings
  (`App.SecondarySettings`) were plain fields. Every settings save replaced them
  (`InitOrRefreshModules` and the other `InitOrRefresh…` methods, and the dummy debrid save)
  while requests and background jobs read them without a lock: the library collection, missing
  episodes, the AniList and manga lists, the transcoder's file routes, the strict file access
  check, the status and the log anonymizer, torrent search, the update check, the AniList
  refresh job, the library size. They are now atomic pointers, read with `Settings()` and
  `SecondarySettings()` (a snapshot; a handler that reads several fields takes it once) and
  replaced with `SetSettings`, `SetDebridSettings` and `SetDummyDebridSettings`. Nothing else
  changes. Regression test: `TestSettingsRefreshWhileRequestsReadThem` in
  `internal/host/settings_refresh_race_test.go` (`-race`; it reported 14 races before).
