# Data race: plugins reading the progress of a download (#161)

Date: 2026-12
Files: `internal/plugin/downloader.go`, `docs/development/testing.md`

## 2026-12 (data race: download progress, #161)

- **The download progress has a lock** (`internal/plugin/downloader.go`): Seanime's plugin
  downloader (`ctx.downloader`) wrote the progress of a download (bytes, percentage, speed,
  status) from the download goroutine while the plugin read the same struct: the `watch`
  callbacks and `getProgress`/`listDownloads` handed JavaScript the pointer itself, and the
  final callback set the speed to 0 from the scheduler goroutine. The download goroutine now
  updates the progress under a lock, and the plugin always gets a copy taken under that lock.
  A plugin that keeps the object from `getProgress` no longer sees it change; it calls
  `getProgress` again (or uses `watch`), as the plugin types describe it ("the current progress"). Test:
  `internal/plugin/downloader_test.go` (reports the race with `-race` before the fix). See
  `../../docs/development/testing.md`.
