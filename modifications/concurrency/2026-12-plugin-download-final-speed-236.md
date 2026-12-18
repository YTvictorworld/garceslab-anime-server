# A watched finished download always reports no speed (#236)

Date: 2026-12
Files: `internal/plugin/downloader.go`, `internal/plugin/downloader_test.go`, `docs/development/testing.md`

## 2026-12 (#236)

`ctx.downloader.watch` (Seanime code) sent the last update of a finished download with the speed
reset to 0 only when the download's cancel reached the watcher before its 1-second tick; when the
tick came first (a race, more likely under load, and always for a watch started after the
download finished) the last update kept the old speed. The tick branch now resets it too. The
download test reads its values inside the plugin runtime's scheduler and asserts outside it, so
a failure fails instead of hanging the scheduler; regression test
`TestDownloaderWatchOfAFinishedDownloadReportsNoSpeed`.
