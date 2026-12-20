# Stopping the server no longer loses the last progress save (#325)

Date: 2026-12
Files: `internal/core/app.go`, `internal/core/modules.go`, `internal/core/app_cleanup_test.go`, `internal/host/shutdown_order_test.go`

## 2026-12 (#325)

- **The cleanup runs last added first, so the databases close after the modules**
  (`internal/core/app.go`, `internal/core/modules.go`): Seanime ran the cleanup functions in the
  order they were added. `NewApp` adds the closing of `profiles.db` before `initModulesOnce` adds
  the playback module's `Close`, which waits for the media core's last progress and watch history
  saves, all of them to `profiles.db`. On the cleanup before an update restart, `profiles.db` was
  already closed when they ran: they failed with "database is closed" and the last progress was
  lost. `Cleanup` now runs the functions last added first, like `defer`, and `NewApp` adds the
  closing of `profiles.db` before the profiles runtime's wait, so the order is: torrent streaming,
  transcoder, playback module, episode availability, AniList cache layers, extension repository,
  profiles runtime, `profiles.db`. Adding and running the functions no longer race (the torrent
  streaming settings add one each time they are saved). `seanime.db` is not closed by the cleanup
  (the process exits after it), as in Seanime. Tests:
  `TestShutdownClosesProfilesDBAfterThePlaybackModuleFinishes` in `shutdown_order_test.go`,
  `TestCleanupRunsLastAddedFirst` and `TestCleanupFunctionsCanBeAddedWhileCleanupRuns` in
  `app_cleanup_test.go`.
