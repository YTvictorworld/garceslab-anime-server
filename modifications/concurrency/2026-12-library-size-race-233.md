# The library size is stored and read without a data race (#233)

Date: 2026-12
Files: `internal/core/app.go`, `internal/core/watcher.go`, `internal/core/watcher_test.go`, `internal/handlers/anime_collection.go`, `internal/handlers/nakama.go`, `docs/development/testing.md`

## 2026-12 (#233)

Seanime kept the total size of the library folders in a plain field of the app
(`TotalLibrarySize`). `UpdateLibrarySize` wrote it from a goroutine, at startup and, since the
local library scanner is parked (#232), on every settings save, while the library collection and
the Nakama library read it for their stats: a data race. The size is now an atomic value written
by `UpdateLibrarySize` and read through `App.LibrarySize()`; the field is gone. Nothing changes
in what the app shows. Regression test: `TestLibrarySizeUpdateAndReadDoNotRace` (`-race`).
