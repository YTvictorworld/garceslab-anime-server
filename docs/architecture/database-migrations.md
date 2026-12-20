# Database migrations
<!-- summary: How the server's SQLite files get their tables: versioned migrations per module in schema_versions, version 1 as a snapshot of the old schema, adding a migration, and trying the migrations on a copy of a real data folder -->

The server keeps its data in SQLite files in the data folder: `seanime.db` (settings, the
library's files and playlists, the catalog's account and fillers, the debrid settings, the
parked features' tables…) and `profiles.db` (profiles and everything per profile). Several
modules have tables in the same file; who owns each table is in
[internal/archtest/table_owners.txt](../../internal/archtest/table_owners.txt).

Since refactor step S-20 (#323), every file has a `schema_versions` table and every owner has its
own numbered list of migrations (`internal/shared/sqlitex`, `Migrate`):

```
schema_versions(module TEXT, version INTEGER, name TEXT, applied_at INTEGER, PRIMARY KEY (module, version))
```

At startup the server runs, for each owner in a fixed order, the migrations newer than the
version recorded for it, each in a transaction together with its row. A file recorded at a newer
version than the build knows is refused (it comes from a newer build).

## Version 1 is a snapshot of the old schema

Before S-20, seanime.db was migrated by one GORM `AutoMigrate` call over every model on every
start, and profiles.db by one hand-written list for the whole file
(`internal/profiles/store`, versions 1 and 2, recorded in `profiles_schema_version`). Version 1 of
each owner reproduces that exactly, so an existing file only gains the `schema_versions` table:

- **seanime.db:** version 1 of each owner is `AutoMigrate` of its models (`db.Schemas`; the
  models whose package is still `internal/database/models` are listed there by owner, the
  modules' and the parked features' come from `internal/host`). On a new file it creates the
  tables; on a file from any older build it adds what is missing and changes nothing else, as
  the old call did; then it is recorded and never runs again.
- **profiles.db:** the old list is split per module, in this order (the other tables reference
  `profiles(id)`):
  - `profiles` (`internal/modules/profiles/infrastructure/sqlite/schema.go`): on a file made
    before S-20 (it has `profiles_schema_version`) it runs the old list, which has nothing to do
    at its last version (and rebuilds `profile_audit` on a file from before phase 4, as before);
    on a new file it creates its tables and fills in `profiles_schema_version` with the old
    versions, so an older build opens the file as one of its own. That table stays, frozen.
  - `library` and `catalog` (`infrastructure/sqlite/schema.go` of each): on a file made before
    S-20 all their tables already exist, so version 1 is recorded without running
    (`ModuleSchema.AdoptTables`); on a new file it creates them.
- `catalog-cache.db` is only a cache and keeps its own scheme (`PRAGMA user_version`; another
  version drops and rebuilds the table).

## Adding a migration

1. Add the next version to the owner's list (`Migration{Version: n+1, Name: …, Apply: …}`),
   never change a released one. Use `sqlitex.ExecAll(...)` for SQL statements; for a GORM
   model of seanime.db, `sqlitex.AutoMigrate(&NewModel{})` adds a table or columns.
2. A table that changes in a way SQLite can't do in place (a `CHECK`, a column type) is rebuilt:
   create the new table, copy the rows, drop the old one, rename (see the profiles module's old
   version 2 in `internal/profiles/store/migrations.go`).
3. A new table also gets its line in `table_owners.txt`.
4. Test it on a new file and on a file from the previous version, with data
   (`internal/profiles/store/module_schemas_test.go` and
   `internal/host/database_migrations_test.go` show how), and run the check below on a copy of a
   real data folder.

## Trying the migrations on a copy of a real data folder

`scripts/migrations-check.sh` runs the migrations of the current code on a **copy** of a data
folder and compares, for seanime.db and profiles.db: the schema (every table and index with its
SQL, without `schema_versions`), the number of rows of every table, `PRAGMA integrity_check` and
`PRAGMA foreign_key_check`, before and after; then it runs the migrations a second time and checks
that nothing changes. It never writes to the folder it is given (it checks the files' checksums at
the end) and needs `sqlite3` and Go.

```sh
# 1. Copy the data folder with the server STOPPED (the files are in WAL mode: a copy taken while
#    the server writes can be incomplete), or take the copy with sqlite3's .backup.
# 2. Run the check on the copy:
scripts/migrations-check.sh /path/to/copy-of-data-folder
KEEP=1 scripts/migrations-check.sh /path/to/copy   # keep the work folder (dumps and diffs)
```

It ends with `OK: the migrations only added schema_versions`, or `FAIL` and the differences. The
migrations themselves run through `go run ./cmd/migrate-databases -datadir <copy> -on-a-copy`
(`host.MigrateDatabases`: the same migrations as a server start, and nothing else).

A schema difference on a file from a much older build is not necessarily a problem: version 1
adds the columns such a file lacks, exactly as the old `AutoMigrate` did on every start. Compare
it with what the previous build does to the same copy before deciding.
