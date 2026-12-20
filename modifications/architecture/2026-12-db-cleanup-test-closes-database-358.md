# The database cleanup test closes its database and writes small rows (#358)

Date: 2026-12
Files: `internal/database/db/database_cleanup_test.go`.

## 2026-12 (#358)

Nothing changes for people using the app; production code was not affected.

Upstream Seanime's `TestDatabaseCleanupManager` writes 10,000 rows of 500 KB (about 5.5 GB of
database file per run) and never closes the database. `t.TempDir` removed the directory, but the
open handles kept the deleted file and its WAL alive, so each `-count` iteration leaked its disk
space and descriptors until the process ended: `go test -count=10` could fill the disk and fail
with `disk I/O error (778)`, and a killed run left its directory in `/tmp`. Here:

- the test closes the database in `t.Cleanup`;
- the 1,000 background writers are waited for (before: a fixed 20 s sleep, and they could outlive
  the test);
- the rows are small (the trims count rows, not bytes), so a run writes a few MB.
