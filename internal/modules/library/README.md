# Library module

The library is what each profile keeps about what it watches: the watch history and "continue
watching" (continuity), and the progress of an episode written to the profile's list. Refactor
step S-17c moved them here (issue #217). Nothing changed for the web, the TV or plugins: the same
endpoints, the same tables and the same TypeScript names.

- `module.go`: the wiring (only `internal/host` imports it). The pieces are still built by
  `core.NewApp`, because the legacy players that use them are built there; host passes the
  constructors through `core.ConfigOptions` (`internal/host/run.go`):
  - `NewContinuity`: the watch history manager, on the app's file cache (the history of the
    server without profiles);
  - `NewProfileHistory`: the per-profile history store on `profiles.db`, which the profiles
    runtime plugs into the manager (`SetHistoryStore`, `internal/core/profiles.go`);
  - `NewProgress`: the `Progress` contract on the playback's platform. Its only user, the desktop
    playback manager, is parked (`internal/parked/mediaplayers`, #143), so nothing wires it now;
    a player that writes progress through `library` uses it.

  No routes and no background work yet: the continuity endpoints are still
  `internal/handlers/continuity.go`.
- `contracts/continuity` (package `continuity`, TypeScript prefix `Continuity_` as before): the
  history types (`WatchHistoryItem`, `Kind`, `Settings`, the options and responses), the
  `Manager` interface that legacy code holds (players, handlers, plugins) and the `HistoryStore`
  interface. Only the standard library.
- `contracts/history` (package `history`, no TypeScript prefix, as before): the shape of the
  watch history rows in a profile export (`WatchHistoryRow`, `EpisodeProgressRow`).
- `contracts/progress.go` (package `contracts`): `Progress`, how far a profile got in an anime,
  written to its list.
- `application/continuity`: the manager (was `internal/continuity`, moved as it was: the
  pluggable store, the 5 % / 90 % rules, the hooks). `contracts.go` gives the contract's types
  their old names inside the package. Its hook events (`hook_events.go`) stay here because one
  of them carries the scanned `LocalFile`s, which a contract can't import yet (S-14).
- `application/progress`: the use case behind `Progress` (the platform's `UpdateEntryProgress`,
  read on every call).
- `infrastructure/sqlite`: the per-profile history store (`history.go`, was
  `internal/profiles/history`): the tables `watch_history` and `episode_progress` of
  `profiles.db`.

## What is still outside the module and why

| What | Where | Why it is not in the module yet |
|---|---|---|
| The per-profile lists (`list_entries`, `custom_lists`, `custom_list_items`, `favourites`, `activity_log`): the local platform, the per-profile router, the list importer and export | `internal/profiles/localplatform`, `internal/profiles/router`, `internal/profiles/importer` | the handlers and `core` use about 15 of their types and 40 of their methods directly, several of those types are GORM rows (`EntryRow`) and the export reads the tables with its own SQL. A contract can't carry GORM tags and legacy code may import only contracts, so moving them is a rewrite (contract types, mapping, handlers), which goes in its own PR |
| The anime library entries (everything that holds a `LocalFile`) | `internal/library/entries` | legacy code and the parked onlinestream contracts import it, and it needs `LocalFile` (S-14) |
| `playlists`, `playlist_entries`, `silenced_media_entries` (seanime.db) | `internal/database/models`, `internal/database/db`, `internal/database/db_bridge` | their models are API types (`Models_*`) read by the handlers and the plugins, and the playlists hold library entries |
| The local files and their cache | `internal/database/db_bridge` | they belong to the scanner (parked after S-14) |
| The playback manager (desktop players, manual tracking of external players) | was `internal/library/playbackmanager` | parked with the desktop players right after this step (S-16c, #143): `internal/parked/mediaplayers` |
| The continuity and list endpoints | `internal/handlers` | they move to `webapi/` later |

**`mobile/`** calls `core.NewApp` without `internal/host`, so it passes none of the constructors:
there the app has no continuity manager and no per-profile history store. `mobile/` can't import a module (archtest),
and it is planned to be parked.
