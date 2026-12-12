# Offline mode (parked)

**Parked** in refactor step S-16a (#51, #155): switched off, with only this skeleton and its
database left. Garceslab Anime runs on a home server that is always online, with local profiles
instead of an AniList account, so offline mode (a desktop feature of Seanime) wasn't used.

## What it did

- **Offline mode:** the user picked anime and manga to keep ("Save locally" on an entry page, or
  automatically what they were watching or reading). The server kept their AniList list entries,
  metadata, cover, banner and episode images, and downloaded manga chapters in
  `<data dir>/offline/` (`local.db` plus an asset folder). With `offline = true` (or the toggle in
  the web), an offline platform answered every AniList call from that copy, progress was saved
  locally, and "Sync" sent the changes to AniList once back online. A cron job refreshed the copy
  every 30 minutes.
- **The "no account" (simulated) platform:** without an AniList login, Seanime kept an
  AniList-shaped collection in `local.db` and could upload it to an AniList account later
  ("Upload to AniList").
- Routes: the twelve `/api/v1/local/*` routes (track/untrack, tracked items, sync, queue, send to
  AniList, local-changes flag, storage size, upload the local account, set offline mode).

## What is left

- `models/`: the database `<data dir>/offline/local.db` with its six tables (`settings`,
  `local_collections`, `simulated_collections`, `anime_snapshots`, `manga_snapshots`,
  `tracked_media`), migrated exactly as before, so an existing database opens the same
  (`database_test.go` checks the schema against one made by the old code). The JSON columns are
  plain `[]byte` here (same SQLite type).
- **Still used:** creating a profile can import the anime collection of the "no account" mode
  ("server-local-account" source of the profile importer, owner's decision). `internal/host`
  builds that reader from `models.Database.SimulatedAnimeCollection` and passes it to core.
- `contracts/`: the `OfflineMode` interface a new implementation must offer and the route types
  (`TrackedMediaItem`, `QueueState`, `QueueMediaTask`), with the same names and JSON, so the
  generated types `Local_*` don't change.
- `module.go`: the switched-off implementation (`OfflineMode()` returns `ErrParked`) and the module
  `internal/host` lists, which mounts the routes.
- `webapi/local.go`: the same twelve routes; each answers `501` with
  `{"error": "Offline mode: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
- `offline = true` in the config is ignored, with a warning in the log; the profiles platform is
  always used. The offline settings of `models.Settings` (auto-refresh, auto-save current media)
  still load and save, and do nothing.
- The web shows "Save locally", the Offline sidebar entry and "Upload to AniList" disabled
  ("Coming soon"). The TV app never called these routes.

## TODO to bring it back

Future work: [#137](https://github.com/YTvictorworld/garceslab-anime-server/issues/137) (all parked features: [#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. Decide what "offline" means for Garceslab Anime: the TV losing the connection to the server, or
   the server losing internet (then debrid streaming doesn't work anyway).
2. Make it a module (`internal/modules/offline`): keeping copies and syncing back to the library
   module (progress) and the catalog module (metadata), through their contracts, per profile
   (the old code knew one AniList user only).
3. Own `local.db` in its `infrastructure/` (move `models/` there) and read settings through the
   settings store passed in.
4. Bring back the cron refresh as a job the module starts and stops.
5. Make the routes answer again, enable the web's buttons, and remove offline mode from the parked
   list in `docs/architecture/overview.md`.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`):

- `internal/local/`: `manager.go` (tracking, snapshots, collections), `sync.go`,
  `sync_helpers.go`, `diff.go` (the sync queue), `database.go`, `database_helpers.go`,
  `database_models.go` (the models, now in `models/`), `metadata.go` (the offline metadata
  provider), tests.
- `internal/platforms/offline_platform/offline_platform.go` and
  `internal/platforms/simulated_platform/` (the "no account" platform).
- `internal/handlers/local.go` (the twelve handlers, now in `webapi/`), `internal/core/offline.go`
  (`SetOfflineMode`), the offline parts of `internal/core/app.go`, `anilist.go`, `modules.go`,
  `profiles.go`, `config.go` (the offline settings store), `internal/cron/cron.go` and
  `refresh_anilist.go` (`SyncLocalDataJob`), and `internal/host/legacy.go`.
- The web: `seanime-web/src/app/(main)/sync/`, `_features/offline/`,
  `_features/media/_containers/media-sync-track-button.tsx`.
