# Stopping the playback coordinator waits, for a bounded time, for the work it started (#279)

Date: 2026-12
Files: `internal/modules/playback/infrastructure/mediacore/mediacore.go`, `internal/modules/playback/infrastructure/mediacore/mediacore_test.go`, `internal/modules/playback/module.go`, `internal/modules/playback/module_close_test.go`, `docs/development/testing.md`

## 2026-12 (#279)

- **Stopping the media core coordinator waits, for a bounded time, for the work it started**
  (`internal/modules/playback/infrastructure/mediacore/mediacore.go`,
  `internal/modules/playback/module.go`): Seanime's `Close` only closed a stop channel and the
  backends, then returned. The watch history write the shared effects goroutine was doing (save,
  then trim of the oldest items), the progress update started after a completed episode and the
  event callbacks kept running after it: on shutdown (or in a test, whose temp dir was being
  removed) a write could land after `Close`. Now every goroutine the coordinator owns (backend
  listeners, event loop, shared effects, progress updates, event callbacks) is tracked. `Close`
  only signals and never waits: it cancels the coordinator's context (the progress update uses
  it), stops the event loop, closes the backends and all subscribers; any goroutine can call it,
  an event callback included, and more than once. `Shutdown(ctx)` calls `Close`, then waits for
  those goroutines until `ctx` ends, and then logs which ones are still running. The playback
  module's `Close` (run by the server's cleanup, also before restarting for an update) calls
  `Shutdown` with a 10 second limit, so a stuck callback can't hang it. Sending to a subscriber
  and closing it are now exclusive, so an event is never sent on a closed channel, and closing
  a subscriber stops a send that waits for it at once; a subscriber created after `Close` gets
  a closed channel. Tests: `TestCoordinatorCloseWaitsForWatchHistoryWrite`,
  `TestCoordinatorCloseCancelsProgressUpdate`, `TestCoordinatorCloseFromEventCallbacks` and
  `TestCoordinatorShutdownGivesUpOnStuckCallback` in `mediacore_test.go`,
  `TestModuleCloseDoesNotHangOnStuckCallback` in `module_close_test.go`. See
  `docs/development/testing.md` (Data races).
