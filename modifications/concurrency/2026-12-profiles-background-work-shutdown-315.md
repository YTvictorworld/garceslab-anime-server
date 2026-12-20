# Stopping the server waits for the profiles' background list updates (#315)

Date: 2026-12
Files: `internal/core/profiles.go`, `internal/core/profiles_background.go`, `internal/core/profiles_background_test.go`, `internal/core/app.go`, `internal/modules/playback/application/viewersessions/viewersessions.go`, `internal/modules/playback/application/viewersessions/close_test.go`, `internal/modules/playback/module.go`, `internal/handlers/profiles_m2_test.go`, `internal/handlers/profiles_test.go`, `docs/development/testing.md`

## 2026-12 (#315)

- **The profiles' mark watching is owned by the profiles runtime and waited for on shutdown**
  (`internal/core/profiles.go`, `internal/core/profiles_background.go`, `internal/core/app.go`):
  when a device's player opened an episode (manual tracking start) or the relayed playback
  loaded one, the anime was moved to "Watching" in a bare goroutine nobody waited for. It could
  still be writing the profile's list in `profiles.db` after the server's cleanup had closed it
  (in a test, while its temp dir was being removed: "TempDir RemoveAll cleanup: directory not
  empty" in `TestSyncCurrentProgressThroughTheRoutes`). Now it runs through the runtime's tracked
  background work: `Close` cancels it and refuses new work without waiting; `Shutdown(ctx)` calls
  `Close`, waits until `ctx` ends and logs what is still running. The server's cleanup calls
  `Shutdown` with a 10 second limit before closing `profiles.db`. Tests:
  `TestProfilesRuntimeShutdownWaitsForTheMarkWatching`,
  `TestProfilesRuntimeShutdownGivesUpOnStuckWork` and
  `TestProfilesRuntimeClosedStartsNoMarkWatching` in `profiles_background_test.go`. See
  `docs/development/testing.md` (Data races).
- **The viewer sessions' idle and disconnect checks stop with the playback module**
  (`internal/modules/playback/application/viewersessions/viewersessions.go`,
  `internal/modules/playback/module.go`): they ran on a context nothing cancelled, so they never
  stopped. The playback module's `Close` now stops them and waits for them. Test:
  `TestCloseStopsTheRegistryChecks` in `close_test.go`.
