# The settings are kept in a store passed in at startup instead of a global variable (#111)

Date: 2026-12
Files: `internal/shared/settings/`, `internal/database/db/db.go`, `internal/database/db/settings.go`, `internal/local/database.go`, `internal/local/database_helpers.go`, `internal/local/manager.go`, `internal/core/config.go`, `internal/core/app.go`, `internal/host/legacy.go`, `internal/host/run.go`, `internal/handlers/videocore_test.go`, `internal/plugin/app_settings_test.go`, `internal/plugin/secure_test.go`, `internal/library/autoscanner/autoscanner_test.go`, `codegen/generated/public_structs.json`, `docs/architecture/overview.md`, `CONTRIBUTING.md`, `AGENTS.md`

## 2026-12 (refactor step S-07, #111)

Nothing changes for people using the app: the settings are read, saved and shown exactly as
before (locked by the characterization tests of #110, which don't change).

- **`internal/shared/settings.Store`**: the current value of a group of settings behind an
  `atomic.Pointer` (`Get`, `Set`). A reader always gets a whole value and never races with a save.
  Tests in `store_test.go`, run with `-race`.
- **The app settings cache** (`internal/database/db/settings.go`): Seanime kept it in the package
  variable `CurrSettings`, which `UpsertSettings` wrote and `GetSettings` read without a lock (a
  data race, and every database in the process shared it). It is now the `Database`'s store,
  passed in by `internal/host` (`NewDatabaseWithSettingsStore`; `NewDatabase` creates its own).
  `CurrSettings` is now a deprecated function that reads the store `internal/host` created, until
  it is removed (S-19). Regression test: `settings_race_test.go` (concurrent reads and saves) fails
  with `-race` on the old code and passes now.
- **The offline-mode settings cache** (`internal/local/database_helpers.go`): the same change for
  Seanime's `local.CurrSettings` (never filled, so every read still goes to the database).
- `internal/host` creates the stores (`newSettingsStores`) and passes them through
  `core.ConfigOptions.Settings` to both databases. The tests no longer reset the global by hand:
  each test database has its own store.
