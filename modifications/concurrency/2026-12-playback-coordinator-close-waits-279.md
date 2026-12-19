# Closing the playback coordinator waits for the work it started (#279)

Date: 2026-12
Files: `internal/modules/playback/infrastructure/mediacore/mediacore.go`, `internal/modules/playback/infrastructure/mediacore/mediacore_test.go`, `docs/development/testing.md`

## 2026-12 (#279)

- **The media core coordinator's `Close` stops and waits for its goroutines**
  (`internal/modules/playback/infrastructure/mediacore/mediacore.go`): Seanime's `Close` only
  closed a stop channel and the backends, then returned. The watch history write the shared
  effects goroutine was doing (save, then trim of the oldest items), the progress update started
  after a completed episode and the event callbacks kept running after it: on shutdown (or in a
  test, whose temp dir was being removed) a write could land after `Close`. Now every goroutine
  the coordinator owns (backend listeners, event loop, shared effects, progress updates, event
  callbacks) is tracked; `Close` cancels the coordinator's context (the progress update uses it),
  stops the event loop, closes the backends and all subscribers, then waits for them. A callback
  may call `Close` itself: it doesn't wait for its own goroutine, nor for another callback that is
  closing at the same time; `Close` can be called again. Sending to a subscriber and closing it
  are now exclusive, so an event is never sent on a closed channel, and a subscriber created
  after `Close` gets a closed channel. Tests: `TestCoordinatorCloseWaitsForWatchHistoryWrite`,
  `TestCoordinatorCloseCancelsProgressUpdate` and `TestCoordinatorCloseFromEventCallbacks` in
  `mediacore_test.go`. See `docs/development/testing.md` (Data races).
