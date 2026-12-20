# Library module

The library is what each profile keeps about what it watches: the watch history and "continue
watching" (continuity), the progress of an episode written to the profile's list, the lists
themselves (entries, custom lists, favourites, the activity log, the list imports) and the
playlists. Refactor step S-17c moved the first two here (issue #217), S-17d the lists and the
playlist queries (issue #227). Nothing changed for the web, the TV or plugins: the same endpoints,
the same tables and the same TypeScript names.

- `module.go`: the wiring (only `internal/host` imports it). The pieces are still built by
  `core.NewApp`, because the legacy players that use them are built there; host passes the
  constructors through `core.ConfigOptions` (`internal/host/run.go`):
  - `NewContinuity`: the watch history manager, on the app's file cache (the history of the
    server without profiles);
  - `NewProfileHistory`: the per-profile history store on `profiles.db` (the handle
    `internal/host` opened, S-12), which the profiles runtime plugs into the manager
    (`SetHistoryStore`, `internal/core/profiles.go`);
  - `NewProgress`: the `Progress` contract on the playback's platform. Its only user, the desktop
    playback manager, is parked (`internal/parked/mediaplayers`, #143), so nothing wires it now;
    a player that writes progress through `library` uses it;
  - `NewProfileLists`: the per-profile lists on profiles.db (the handle `internal/host` opened,
    and the profiles contract's `Service` for the active profiles; `router.New`), the platform
    installed behind the app's AniList platform (`ProfilesRuntime.Router` in
    `internal/core/profiles.go`);
  - `NewPlaylists`: the playlist queries on seanime.db, the `anime.PlaylistStore` the playlist
    handlers and the playlist manager use.

  `New` builds the module itself: since S-12 it serves the current profile's list routes
  (`webapi/`); host gives it the lists `core.NewApp` built and the collection refresh. No
  background work; the continuity endpoints are still `internal/handlers/continuity.go`.
- `webapi/` (S-12): the current profile's list routes, moved from `internal/handlers` with their
  file names (the web groups endpoints by file name): `profiles_library.go` (favourites, the
  entry editor, custom list rename and order, recently watched) and `profiles_data.go` (the
  custom lists and the activity; the rest of that web group, the profile's settings, imports and
  export, is the profiles module's file of the same name). The answers are the same: 401
  `PROFILE_REQUIRED` without a profile, 503 without per-profile lists.
- `contracts/continuity` (package `continuity`, TypeScript prefix `Continuity_` as before): the
  history types (`WatchHistoryItem`, `Kind`, `Settings`, the options and responses), the
  `Manager` interface that legacy code holds (players, handlers, plugins) and the `HistoryStore`
  interface. Only the standard library.
- `contracts/history` (package `history`, no TypeScript prefix, as before): the shape of the
  watch history rows in a profile export (`WatchHistoryRow`, `EpisodeProgressRow`).
- `contracts/progress.go` (package `contracts`): `Progress`, how far a profile got in an anime,
  written to its list.
- `contracts/lists` (package `lists`, no TypeScript prefix, as in `internal/profiles/localplatform`
  before): `Lists` (every platform call goes to the list of the profile in the context; `For` gives
  one profile's list, `UnionAnimeCollection` merges them for the server-wide features,
  `LanePlatform` adds the playback's owner) and `ProfileList` (one profile's list, with the
  favourites, custom lists, entry editor, activity log, imports and its part of a profile export);
  the types the list endpoints answer with, the import options and AniList readers, the errors.
  Only the standard library and the catalog's contracts.
- `application/continuity`: the manager (was `internal/continuity`, moved as it was: the
  pluggable store, the 5 % / 90 % rules, the hooks). `contracts.go` gives the contract's types
  their old names inside the package. Its hook events (`hook_events.go`) stay here because one
  of them carries the scanned `LocalFile`s, which a contract can't import yet (S-14).
- `application/progress`: the use case behind `Progress` (the platform's `UpdateEntryProgress`,
  read on every call).
- `infrastructure/sqlite`: the per-profile history store (`history.go`, was
  `internal/profiles/history`): the tables `watch_history` and `episode_progress` of
  `profiles.db`.
- `infrastructure/localplatform` (was `internal/profiles/localplatform`, moved as it was): one
  profile's list on the tables `list_entries`, `custom_lists`, `custom_list_items`, `favourites`
  and `activity_log`; `contracts.go` gives the contract's types their old names, and the rows it
  reads with GORM are its own unexported types (`favouriteScan`, `recentlyWatchedScan`).
  `exchange.go` has the activity log and the library's part of a profile export (they were in
  the handlers and the profile export).
- `infrastructure/router` (was `internal/profiles/router`): the `Lists` implementation, one local
  platform per profile; `profile_list.go` adds the imports to a profile's platform. It asks the
  profiles service for the active profiles (`profiles.Service.ActiveProfileIDs`) instead of
  reading the `profiles` table.
- `infrastructure/importer` (the list part of `internal/profiles/importer`): the AniList imports
  (public list, private list with a token, favourites) and the watch history of an export.
- `infrastructure/playlists` (was `internal/database/db_bridge/playlist.go` and
  `legacy_playlist.go`): the playlist queries, unchanged, and `Store`, the `anime.PlaylistStore`.

## What is still outside the module and why

| What | Where | Why it is not in the module yet |
|---|---|---|
| The playlist store's interface (`PlaylistStore`) and the playlist models | `internal/library/entries`, `internal/database/models` | a contract can't carry `Playlist`, which holds library entries and local files (S-14); the models are API types (`Models_*`) |
| The anime library entries (everything that holds a `LocalFile`) | `internal/library/entries` | legacy code and the parked onlinestream contracts import it, and it needs `LocalFile` (S-14) |
| The models of `silenced_media_entries` and `local_files` | `internal/database/models` | the silenced entry is an API type (`Models_*`) and the legacy code builds `LocalFiles` rows; their table code is the module's `infrastructure/sqlite` (`SeanimeDBStore`, the app database's library part) since S-19 (c), and `database.go` registers the tables |
| The local files' cache | `internal/database/db_bridge` | the scanner that wrote them is parked (S-16b, `internal/parked/scanner`); the library entries and the TV still read and edit them through the legacy bridge, which reads the latest row through the app database |
| The playback manager (desktop players, manual tracking of external players) | was `internal/library/playbackmanager` | parked with the desktop players right after this step (S-16c, #143): `internal/parked/mediaplayers` |
| The continuity and playlist endpoints | `internal/handlers` | they move to `webapi/` later (the list endpoints moved in S-12) |

**`mobile/`** calls `core.NewApp` without `internal/host`, so it passes none of the constructors:
there the app has no continuity manager, no per-profile history store, no per-profile lists (so no
profiles runtime, as in offline mode) and no playlists: the playlist routes answer 503 ("playlists
are not available in this build") and the playlist manager refuses a start with an error toast.
It also calls `handlers.InitRoutes` without modules, so the routes that moved into modules in #227,
`GET /api/v1/search/suggest` (`titleindex`) and `/api/v1/tv-updates/*` (`tvupdates`), answer 404
there (before #227 the legacy handlers served them); since S-12 the profile and list routes
(`/api/v1/profiles...`, `/api/v1/avatars`, `/profile-avatars/*`) answer 404 there too (see the
profiles module's README). `mobile/` can't import a module (archtest), and it is planned to be
parked.

## Routes moved from the legacy handlers

- `webapi/web.go` and the files it serves (S-19 (b), #344): the library collection, schedule, anime entries, missing and upcoming episodes, local files, folder picker, open in explorer, file caches and watch history (`continuity.go`), moved from `internal/handlers` with their file names. `WebHandler` serves them (the per-profile list routes stay in `Handler`); the module root exposes them as `Web` (`NewWeb`), mounted by `internal/host` on both servers, and `OpenDirInExplorer` for the Windows tray menu.
