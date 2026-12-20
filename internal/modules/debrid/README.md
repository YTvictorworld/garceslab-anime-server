# Debrid module

The debrid module talks to the debrid services (TorBox, Real-Debrid, AllDebrid, Premiumize, and
a dummy provider for tests): adding torrents, listing them, their files, cached links and stream
links. Refactor step S-13 moved it here from `internal/debrid/{debrid,torbox,realdebrid,
alldebrid,premiumize,dummy}`. Starting and cancelling a stream is not part of it: it is the `playback` module's
(`internal/modules/playback/application/debridstream`, since S-15 (b)).

- `module.go`: the wiring (only `internal/host` imports it). `New(Deps)` takes the logger, the
  app database and the dummy provider's feature flag, and its `Providers()` is the
  `ProviderFactory` the debrid client uses. The debrid client is still built by `core.NewApp`, so
  `internal/host` passes a constructor (`newDebridProviders` in `internal/host/legacy.go`) through
  `core.ConfigOptions.DebridProviders`, and core calls it with its logger and database. No routes
  and no background work yet: the debrid endpoints are still in `internal/handlers/debrid.go`.
  `Models()` returns the GORM models of the module's own table, which host passes to the app
  database (`core.ConfigOptions.ModuleModels`).
- `contracts/` (package `debrid`, import it as `debrid "seanime/internal/modules/debrid/contracts"`
  so codegen names its types `Debrid_…`): the `Provider` interface every service implements, its
  option and result types, the optional `CachedFileLinker` and `AddedTorrentFileLister`, the
  errors, and `ProviderFactory` (new in S-13: build the provider the debrid settings name). It
  needs only the standard library. (`FilterVideoFiles` used `internal/util`, which a contract
  can't import; it moved to its only user, the debrid client, as `filterVideoFiles`.)
- `infrastructure/torbox`, `realdebrid`, `alldebrid`, `premiumize`, `dummy`: the adapters, moved
  as they were. Their TypeScript names keep no prefix, as before (rows in
  `codegen/internal/type_prefixes.go`). Premiumize's magnet hash pattern is compiled where it is
  used (modules have no package-level variables).
- `infrastructure/sqlite`: the module's table `debrid_transfer_hashes` (the `DebridTransferHash`
  model, was in `internal/database/models`; its queries, were in
  `internal/database/db/debrid_transfer_hash.go`) and the Premiumize `HashStore` on top of it
  (was `premiumizeHashStore` in the debrid client).

## Settings

The debrid settings and the dummy debrid settings are cached in two settings stores
(`internal/shared/settings.Store`) that `internal/host` creates (`newSettingsStores`) and passes
through `core.ConfigOptions.Settings` to the app database. They were the package variables
`db.CurrentDebridSettings` and `db.CurrentDummyDebridSettings`, read and written without a lock
(data race #201). Loading and saving didn't change: the same rows, the same endpoints, the same
caching rules (locked by `internal/database/db/debrid_settings_characterization_test.go`).

## What is still outside the module and why

| What | Where | Why it is not in the module yet |
|---|---|---|
| `debrid_settings`, `dummy_debrid_settings` (models `DebridSettings`, `DummyDebridSettings`) | `internal/database/models`, read and saved by `internal/database/db/settings.go` | `core`, `handlers`, `plugin` and the debrid client read them, and they are API types (`Models_DebridSettings`, `Models_DummyDebridSettings`): legacy code may import only a module's `contracts`, and a contract can't hold GORM models |
| `debrid_torrent_items` (model `DebridTorrentItem`) | `internal/database/models`, `internal/database/db/debrid_torrent_item.go` | the debrid endpoints (`handlers/debrid.go`), the plugin API (`plugin/debrid.go`) and the debrid client's download queue read and write it |
| the debrid endpoints | `internal/handlers/debrid.go` | they need the debrid client (stream start) as well; they move to the module's `webapi/` once the client is in `playback` |
| the debrid client | `internal/modules/playback/application/debridstream` | it is the stream start and the local download queue: the `playback` module's since S-15 (b) |

`internal/archtest/table_owners.txt` already gives the four tables to `debrid`. Nothing about the
tables changed (names, columns, indexes, database file); `debrid_transfer_hashes` is now migrated
from the module's model, passed in by host.

**`mobile/`** calls `core.NewApp` without `internal/host`, so it passes no provider factory and no
module models: there the debrid client has no provider and `debrid_transfer_hashes` isn't created.
`mobile/` can't import a module (archtest), and it is planned to be parked (Electron/gomobile).

## Routes moved from the legacy handlers

- `webapi/` (S-19 (b), #344): the debrid settings, the dummy debrid settings and the torrents on the debrid account, moved from `internal/handlers/debrid.go` (same file name: the web's DEBRID group is shared with the playback module's debrid stream routes). The module root exposes them as `Web` (`NewWeb`), mounted by `internal/host` on both servers.
