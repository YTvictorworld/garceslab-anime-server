# The debrid services are a module (#206)

Date: 2026-12
Files: `internal/modules/debrid/`, `internal/debrid/client/repository.go`, `internal/debrid/client/video_files.go`, `internal/database/db/db.go`, `internal/database/db/settings.go`, `internal/database/models/models.go`, `internal/core/config.go`, `internal/core/app.go`, `internal/core/modules.go`, `internal/host/legacy.go`, `internal/host/run.go`, `internal/handlers/settings.go`, `codegen/internal/type_prefixes.go`, `codegen/internal/generate_hook_events_handlers.go`, `codegen/generated/`, `seanime-web/src/api/generated/types.ts`, `internal/extension_repo/goja_plugin_types/app.d.ts`, `docs/architecture/overview.md`, `internal/modules/debrid/README.md`, `AGENTS.md`

## 2026-12 (refactor step S-13, #206)

Nothing changes for people using the app: debrid streams, the debrid settings and the torrent
list work as before (locked by the characterization tests of #202, which moved with the code
and pass unchanged).

- **Moved with `git mv`**: Seanime's `internal/debrid/debrid` (the `Provider` contract) to
  `internal/modules/debrid/contracts` (package `debrid`, TypeScript names `Debrid_…` unchanged),
  and the TorBox, Real-Debrid, AllDebrid, Premiumize and dummy adapters to
  `internal/modules/debrid/infrastructure/<service>`. Small changes the module rules need:
  `FilterVideoFiles` moved to its only user, the debrid client (`filterVideoFiles`), because a
  contract can't import `internal/util`; Premiumize's magnet hash pattern is compiled where it is
  used instead of a package variable.
- **The provider switch** of the debrid client's `InitializeProvider` moved to the module
  (`Module.NewProvider`, the new `ProviderFactory` contract), with the same cases and the same
  "dummy provider is disabled" warning. `internal/host` passes a constructor to `core.NewApp`
  (`ConfigOptions.DebridProviders`), which builds it with its logger, database and the dummy
  feature flag for the debrid client. `mobile/` passes none.
- **The table `debrid_transfer_hashes`** (Premiumize's transfer hashes) moved to the module
  (`infrastructure/sqlite`: the model, its queries and the Premiumize hash store, which was in the
  debrid client); host passes its model to the app database (`ConfigOptions.ModuleModels`). Same
  table, columns and index. The other debrid tables stay in `internal/database` while legacy code
  reads them (see the module's `README.md`).
- **The debrid settings caches** (`internal/database/db/settings.go`): Seanime kept the debrid
  and dummy debrid settings in the package variables `CurrentDebridSettings` and
  `CurrentDummyDebridSettings`, read and written without a lock (data race #201). They are now
  two settings stores of the app database, created by `internal/host` and passed in, with the
  same caching rules. Regression test: `debrid_settings_race_test.go`, which fails with `-race`
  on the old code.
- **The first setup** (`internal/handlers/settings.go`, `HandleGettingStarted`) changed the
  cached debrid settings in place before saving them, while the modules refresh read them (also
  #201). It now saves a changed copy (`enableDebridFromGettingStarted`); regression test
  `getting_started_debrid_test.go`, which fails with `-race` on the old code.
