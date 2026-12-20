# The update check's cached latest release is read and reset safely (#334)

Date: 2026-12
Files: `internal/updater/updater.go`, `internal/updater/download.go`, `docs/development/testing.md`

## 2026-12 (update check, #334)

- **The cached latest release is guarded by a lock** (Seanime code, `internal/updater`):
  `Updater.hasCheckedForUpdate` and `Updater.LatestRelease` were plain fields. The update check
  (`GetLatestRelease`) wrote them while the releases cron job and the "check for updates" route
  reset the flag (`ShouldRefetchReleases`) and the download read the release, from other
  goroutines. Both now sit behind one mutex; the release is read with `LatestRelease()`. The
  release is fetched without holding the lock, and a refetch asked for while a check was already
  fetching still happens on the next check. Update checks are turned off in this build
  (`UpdatesDisabled`), so this only matters if they are turned on again. Regression test:
  `TestUpdater_RefetchRequestedWhileCheckingForUpdates` in
  `internal/updater/release_cache_334_test.go` (`-race`).
