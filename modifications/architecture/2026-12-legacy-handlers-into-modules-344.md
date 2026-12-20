# The last legacy route handlers move into modules; internal/handlers is deleted (#344)

Date: 2026-12
Files: `internal/handlers/` (removed: every file moved), `internal/modules/security/`, `internal/modules/system/`, `internal/modules/settings/` (new), `internal/modules/{catalog,library,playback,debrid,releases}/webapi/` and their `module.go`, `internal/modules/profiles/webapi/profiles_hooks.go`, `internal/modules/profiles/webapi/hooks.go`, `internal/modules/extensions/webapi/events_webview.go`, `internal/core/feature_flags.go` (to `internal/modules/system/contracts/features`), `internal/core/flags.go`, `internal/core/app.go`, `internal/core/profiles.go`, `internal/host/routes.go`, `internal/host/web_modules.go`, `internal/host/legacyapp/`, `internal/host/legacy.go`, `internal/host/moduleset.go`, `internal/host/mobile.go`, `internal/host/run.go`, `internal/host/run_windows.go`, `internal/archtest/legacy_allowlist.txt`, `codegen/internal/`, `codegen/generated/`, `seanime-web/src/api/generated/types.ts`, `seanime-web/src/api/generated/endpoint.types.ts`, docs

## 2026-12 (refactor step S-19 (b), #344)

Nothing changes for people using the app: the same routes give the same answers, the middleware
runs in the same order, and the generated TypeScript declarations are the same (only their
`Filepath`/`Package` comments and the order of the sections in `types.ts` change).

- **Where the routes went** (Seanime code from `internal/handlers`, files kept their names): the
  request checks and the AniList login to a new `security` module; the status, logs, memory
  profiles, announcements, app updates and their downloads, the torrent file download, API docs,
  video and image proxy and the event websocket to a new `system` module; settings, first setup
  and theme to a new `settings` module; AniList, MyAnimeList, metadata, manga lists, custom sources
  and the episode collection to `catalog`; library, anime entries, local files, folder picker,
  explorer, file caches and watch history to `library`; transcoder, video core, playlists and
  torrent streaming to `playback`; debrid settings and torrents to `debrid`; torrent search and
  auto-select to `releases`; the per-profile hooks to `profiles`; the clients' websocket events to
  `extensions`. The route setup is `internal/host/routes.go`.
- **The legacy app** (`core.App`) is read through `internal/host/legacyapp`, an adapter that
  implements each module's `App` interface; the modules don't import `internal/core`. The
  features that can be switched off (`FeatureKey`, `FeatureManager`, `FeatureFlags`) moved from
  `internal/core` to `internal/modules/system/contracts/features` (TypeScript names
  `INTERNAL_FeatureKey` and `INTERNAL_FeatureFlags` kept by a codegen row);
  `ErrAnilistLoginDisabled` is the profiles contract's (same message).
- **No package-level state in the moved code**: the handlers' caches, the failed-login and
  websocket rate limit counters, the video proxy's clients and the torrent file download
  challenges are fields of each handler.
- **Data race fixed** (Seanime code): the AniList anime and manga tag lists, the API docs and the
  newest log name were package variables that concurrent requests read and wrote, and an AniList
  refresh cleared the tag lists from another goroutine. They became atomic pointers (then handler
  fields). Tests: `TestTagListCachesAreSafeForConcurrentRequests`,
  `TestDocsCacheIsSafeForConcurrentRequests`, `TestNewestLogFilenameIsSafeForConcurrentRequests`
  (fail on the old code under `-race`).
- **Architecture test**: the exception `core internal/handlers internal/core` is gone (8 → 7).
- **Codegen**: rows for `security`, `system`, `settings` and the new `webapi` folders (no prefix,
  as `internal/handlers` had none); the `debrid.go` split group is now the debrid and playback
  modules' webapi; `internal/handlers` is read only if it exists.
