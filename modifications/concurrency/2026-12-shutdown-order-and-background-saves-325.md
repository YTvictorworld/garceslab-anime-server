# Stopping the server no longer loses the last progress save (#325)

Date: 2026-12
Files: `internal/core/app.go`, `internal/core/modules.go`, `internal/core/app_cleanup_test.go`, `internal/host/shutdown_order_test.go`, `internal/core/background.go`, `internal/core/background_test.go`, `internal/core/profiles_background.go`, `internal/handlers/settings.go`, `internal/handlers/getting_started_background_test.go`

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
- **The first setup's streaming saves are waited for when the server stops**
  (`internal/core/background.go`, `internal/handlers/settings.go`): the first setup
  (`HandleGettingStarted`) turned on the torrent streaming, transcoding and debrid it chose in bare
  goroutines that outlived the request, and nothing waited for them: a stop right after the first
  setup could cut a save to `seanime.db` off. They now go through `App.RunInBackground`, the
  tracked background work of #315 (`profiles_background.go`): the server's cleanup calls
  `App.ShutdownBackground` after the modules stop, which waits for them (at most 10 seconds) and
  logs what is still running if it gives up. Once the server is stopping, such a save runs in the
  request itself, so it still lands. The other goroutines the issue lists don't write a database:
  the library size update (`localfiles.go`) only keeps the size in memory, and the manga collection
  refresh (`anilist.go`) gets an empty collection from the profiles' router. Tests:
  `TestFirstSetupStreamingSavesAreWaitedForWhenTheServerStops` in
  `getting_started_background_test.go`, `TestShutdownBackgroundWaitsForTheWork`,
  `TestShutdownBackgroundGivesUpAndLaterWorkRunsInTheCaller` and
  `TestRunInBackgroundSurvivesAPanic` in `background_test.go`.
