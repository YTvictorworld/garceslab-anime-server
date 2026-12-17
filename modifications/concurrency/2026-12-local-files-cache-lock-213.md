# The cached list of local files has a lock (#213)

Date: 2026-12
Files: `internal/database/db_bridge/localfiles.go`, `internal/database/db_bridge/localfiles_race_test.go`, `internal/continuity/manager_test.go`, `internal/library/playbackmanager/playback_manager_test.go`, `docs/development/testing.md`

## 2026-12 (#213)

Seanime cached the latest local files and their row id in two package variables
(`CurrLocalFiles`, `CurrLocalFilesDbId`) that requests read and wrote at the same time (a data
race). They are now one cache behind a read/write lock, read and replaced through
`LocalFilesCache()` and `SetLocalFilesCache()`. The caching rules are the same.
