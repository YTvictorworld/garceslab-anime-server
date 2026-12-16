# seanime.db really uses WAL mode and the 30 s busy timeout (#162)

Date: 2026-12
Files: `internal/database/db/db.go`, `internal/testutil/env.go`, `docs/development/testing.md`

## 2026-12 (seanime.db open options applied, #162)

- **Open options of seanime.db** (`internal/database/db/db.go`): Seanime opened the database
  with mattn-style options (`_busy_timeout=30000&_journal_mode=WAL&_synchronous=NORMAL&_cache_size=1000&_foreign_keys=on`),
  but the driver it uses (glebarez/modernc) only reads `_pragma=`, so all of them were ignored:
  the database ran in rollback-journal mode (DELETE), with synchronous=FULL and the driver's
  5 s busy timeout. Every save created, fsynced and deleted a `-journal` file, and a reader and
  a writer blocked each other. The options are now passed as `_pragma=busy_timeout(30000)`,
  `_pragma=journal_mode(WAL)` and `_pragma=synchronous(NORMAL)`, as `profiles.db` already did.
  Foreign keys and the cache size stay as they always were in practice (off, default). Test:
  `TestNewDatabaseAppliesOpenOptions` (`internal/database/db/open_options_test.go`).
- **Test databases are closed** (`internal/testutil/env.go`): `TestEnv.NewDatabase` closes the
  database in `t.Cleanup`, before `t.TempDir()` is removed, and waits (up to 10 s) for a
  connection still in use, so a save still running in the background isn't cut off by the
  folder being deleted ("disk I/O error (5898)"). Test: `TestNewDatabaseCleanupWaitsForRunningSave`
  (`internal/testutil/database_cleanup_test.go`). See `../../docs/development/testing.md`.
