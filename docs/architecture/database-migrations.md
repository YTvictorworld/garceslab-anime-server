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
- **seanime.db, `settings` version 2** (#337): #337 dropped GORM's `default:true` from
  `rich_presence_use_media_title_status`. A file whose settings version 1 ran before that still has
  `DEFAULT true` on the column, and version 1 doesn't run again; version 2 runs `AutoMigrate` of the
  settings model, which rebuilds the table without the DEFAULT, keeping every row and value: the
  same rebuild a file that never ran versioned migrations gets from version 1. Where the DEFAULT
  is already gone (a new file, or one rebuilt by version 1) it does nothing.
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

## seanime.db keeps the additive AutoMigrate of every start

After its versioned migrations, seanime.db still runs GORM's `AutoMigrate` of every model on every
start, exactly as before S-20 (`migrateTables` in `internal/database/db/schemas.go`). It only adds:
a missing table, column or index. So a model that gains a field, or a new model, reaches every
existing install on its next start without a new version, the same as a new install. Without it,
version 1 (which runs once) would leave old installs without the column and they would fail with
"no such column" (`TestANewModelFieldReachesAFileWithVersion1Recorded`). It also creates a table
whose model a caller left out when that owner's version 1 was recorded (the mobile server and
tests don't pass the debrid module's model: `TestDebridTableAfterAStartWithoutTheModuleModels`).
profiles.db has no AutoMigrate: its schema is only its SQL migrations.

## Adding a migration

- **A new field or model in seanime.db:** nothing to add; the additive AutoMigrate creates it.
- **A versioned migration is still needed** for what AutoMigrate doesn't do, or must do once:
  renaming a table or column, moving or rewriting data, dropping a column or a table, and changing
  a column's DEFAULT or type (like settings version 2, #337: on files that already recorded version
  1, the rebuild has to be its own step).
- **SQL migrations on seanime.db must be idempotent**, because the additive AutoMigrate may already
  have done part of the work, and a new file gets every model from version 1: an
  `ALTER TABLE … ADD COLUMN` fails with "duplicate column" on a new install. Check first
  (`tx.Migrator().HasColumn`, `sqlitex.TableExists`), or use `sqlitex.AutoMigrate(&Model{})`.

Then:

1. Add the next version to the owner's list (`Migration{Version: n+1, Name: …, Apply: …}`),
   never change a released one (seanime.db: `laterMigrations` in `schemas.go`; profiles.db: the
   module's `infrastructure/sqlite/schema.go`). `sqlitex.ExecAll(...)` runs SQL statements.
2. A table that changes in a way SQLite can't do in place (a `CHECK`, a column type) is rebuilt:
   create the new table, copy the rows, drop the old one, rename (see the profiles module's old
   version 2 in `internal/profiles/store/migrations.go`).
3. A new table also gets its line in `table_owners.txt`.
4. Test it on a new file and on a file from the previous version, with data
   (`internal/profiles/store/module_schemas_test.go` and
   `internal/host/database_migrations_test.go` show how), and run the check below on a copy of a
   real data folder.

## Two starts at once, and going back to an older build

Each step runs in its own transaction that first takes the file's write lock and then reads the
module's version again, so a second process starting on the same file waits (busy timeout) and
finds the step done instead of running it twice (`TestMigrateFromTwoHandlesAtOnce`).

A file recorded at a newer version than the build knows is refused at startup, for every module
of seanime.db and profiles.db ("the database is at schema version N, newer than this build"):
the newer build may have changed the tables in a way the older one doesn't understand. To recover
after going back to an older build:

- **start the newer build again** (the safe way); or
- **knowingly** delete that module's newer rows from `schema_versions` with the server stopped
  (`DELETE FROM schema_versions WHERE module = '<module>' AND version > <what the older build knows>;`),
  after checking what those versions changed: the older build then runs with tables a newer
  version may have changed, and the newer build will run those versions again when you upgrade
  (they must be idempotent).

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

It ends with `OK: the migrations only added schema_versions …`, or `FAIL` and the differences.
**Expected changes** don't fail: on a seanime.db from before #337 the `settings` table loses the
`DEFAULT true` of `rich_presence_use_media_title_status` and is rebuilt (its SQL then starts with
`CREATE TABLE "settings"  (`, SQLite's text after the rename). The script reports it as "only the
expected change", and its data line (a checksum of every table's rows, in any order) shows the
rows are the same. The list is `expected_schema_changes` in the script; a new intended change
goes there with its issue number.

**Journal mode.** A seanime.db that a server older than #177 last wrote is in `delete` journal
mode (production's was, at the time of this step); the first start with a newer build (this one or
`main`) switches it to WAL, so `seanime.db-wal` and `seanime.db-shm` appear next to it. From then
on a backup must copy `seanime.db-wal` too (with the server stopped), or use sqlite3's `.backup`. The
migrations themselves run through `go run ./cmd/migrate-databases -datadir <copy> -on-a-copy`
(`host.MigrateDatabases`: the same migrations as a server start, and nothing else).

A schema difference on a file from a much older build is not necessarily a problem: version 1
adds the columns such a file lacks, exactly as the old `AutoMigrate` did on every start. Compare
it with what the previous build does to the same copy before deciding.
