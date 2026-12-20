# Versioned database migrations per module (#323)

Date: 2026-12
Files: `internal/shared/sqlitex/migrate.go`, `internal/database/db/db.go`, `internal/database/db/schemas.go`, `internal/core/app.go`, `internal/core/config.go`, `internal/host/run.go`, `internal/host/parked.go`, `internal/host/legacy.go`, `internal/host/migrate_databases.go`, `internal/profiles/store/migrations.go`, `internal/profiles/store/store.go`, `internal/modules/profiles/infrastructure/sqlite/schema.go`, `internal/modules/library/infrastructure/sqlite/schema.go`, `internal/modules/catalog/infrastructure/sqlite/schema.go`, `internal/modules/profiles/module.go`, `internal/modules/library/module.go`, `internal/modules/catalog/module.go`, `cmd/migrate-databases/main.go`, `scripts/migrations-check.sh`, `docs/architecture/database-migrations.md`, `docs/architecture/overview.md`, `docs/development/testing.md`, `AGENTS.md`

## 2026-12 (refactor step S-20, #323)

Nothing changes for people using the app. Existing databases only gain a `schema_versions` table.

- **Migrator** (`internal/shared/sqlitex`): `Migrate` runs each owner module's numbered
  migrations newer than the version recorded in `schema_versions(module, version, name,
  applied_at)`, each in a transaction with its row; a newer file is refused; version 1 can be
  adopted (recorded without running) when all its tables already exist.
- **seanime.db** (Seanime code, `internal/database/db`): the single `AutoMigrate` call on every
  start becomes one schema per owner of `internal/archtest/table_owners.txt` (13 owners, the parked
  features included), whose version 1 is `AutoMigrate` of the owner's models: it runs once on the
  first start with this code (bringing a file from any older build up to date, as the old call
  did) and is then recorded. `core.ConfigOptions.ParkedModels` and `ModuleModels` become
  `DatabaseModels` (models by owner); `db.Options.ExtraModels` becomes `Schemas`.
- **seanime.db keeps the additive AutoMigrate of every start** after its versioned migrations, as
  before: a new model field reaches existing installs without a new version, and a table a
  caller left out of an owner's version 1 is still created. Versioned migrations are for what
  AutoMigrate can't do or must do once.
- **Two starts at once:** each step takes the file's write lock first and reads the version
  again inside its transaction. A file newer than the build is refused for seanime.db too (see
  the page for how to recover after a downgrade). The database package returns a migration error
  instead of exiting, so `cmd/migrate-databases` reports it (the server still stops).
- **settings version 2** (#337): `AutoMigrate` of the settings model again, so a file whose
  settings version 1 ran before #337 also loses the `DEFAULT true` of
  `rich_presence_use_media_title_status` (the table is rebuilt, rows kept), as a file that never
  ran versioned migrations does; a no-op where the DEFAULT is already gone.
- **profiles.db** (Garceslab code): the single list of `internal/profiles/store` is split per
  module (profiles, library, catalog), each in its `infrastructure/sqlite/schema.go`, with the
  same SQL. On a file made before, the profiles module's version 1 runs the old list (nothing to
  do at its last version) and the library's and catalog's are adopted; on a new file each module
  creates its tables and the old `profiles_schema_version` table is filled in, so an older build
  still opens the file.
- **Check on a copy of a real data folder:** `scripts/migrations-check.sh` (with
  `cmd/migrate-databases`) compares schema, row counts, `integrity_check` and
  `foreign_key_check` before and after, and a second run. Tried on a new folder, on folders made
  by v1.0.0, v1.1.0 and `main` with data, and on a copy of the test server's data folder.
