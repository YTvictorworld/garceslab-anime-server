# Each module owns its database tables' code; no architecture exceptions left (#350)

Date: 2026-12
Files: `internal/database/db/` (now a facade without GORM), `internal/database/db_bridge/`, `internal/database/models/`, `internal/host/seanimedb/` (new), `internal/shared/sqlitex/`, `internal/modules/{settings,catalog,library,releases,debrid,playback,extensions,profiles}/` (`database.go`, `infrastructure/sqlite`, `infrastructure/store`), `internal/profiles/metadata/`, `internal/core/{app,config,profiles,profiles_ports,migrations}.go`, `internal/testutil/env.go`, `internal/archtest/legacy_allowlist.txt`, docs.

## 2026-12 (refactor step S-19 (c), #350)

Nothing changes for people using the app.

Upstream Seanime keeps every table's code in `internal/database/db` (one `Database` type with
GORM) and opens seanime.db there. Here (issue #350, refactor step S-19 (c)):

- each table's code (Seanime's `settings.go`, `theme.go`, `account.go`, `mal.go`,
  `media_filler.go`, `media_metadata_parent.go`, `localfiles.go`, `silenced_media_entry.go`,
  `debrid_torrent_item.go`, `token.go`, `nakama.go`, the cleanup trims, and the queries
  `db_bridge` and `customsource` ran with GORM) moved, with `git mv` where it was a file, to the
  `infrastructure/` of the module that owns the table; `db.Database` keeps the same methods
  through the modules' parts, so the callers didn't change;
- `internal/host/seanimedb` opens seanime.db with the same connection options and runs the same
  migrations; each module registers its tables (owner names and versions in `schema_versions`
  unchanged);
- the models used only by their table's code moved with it, each with `TableName()` returning the
  same table name; the others stay in `internal/database/models`;
- the AniList account and theme caches (package variables) and the filler cache (a field) were
  read and written without a lock by concurrent requests: per-database atomic pointers and a lock
  now (separate commit, with regression tests);
- the schema and the data are unchanged (checked on a new file, a file made by `main` and files
  made by v1.1.0 and v2.9.10, and over two starts).
