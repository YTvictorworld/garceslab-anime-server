# More values a settings save replaces are read safely (#331)

Date: 2026-12
Files: `internal/core/app.go`, `internal/core/settings_refs.go`, `internal/core/modules.go`, `internal/host/run_windows.go`, `internal/updater/updater.go`, `internal/updater/announcement.go`, `internal/updater/selfupdate.go`, `internal/handlers/releases.go`

## 2026-12 (settings save, #331)

- **The tray icon's "Open library" reads the library folder safely** (Seanime code,
  `internal/core`): `App.LibraryDir` was a plain field that every settings save
  (`InitOrRefreshModules`) wrote while the tray icon read it. It is now an atomic pointer, read
  with `LibraryDir()`. Regression test: `TestLibraryDirReadWhileSettingsAreSaved` in
  `internal/host/settings_save_races_331_test.go` (`-race`).
- **The update check reads the update channel safely** (Seanime code, `internal/updater`):
  `Updater.UpdateChannel` and the "check for updates" switch were plain fields that every
  settings save (`InitOrRefreshModules`) wrote while the self-update route, the update check and
  the self-updater read them. They are now atomic, read with `UpdateChannel()` and set with
  `SetUpdateChannel` and `SetEnabled`. Regression tests: `TestUpdateChannelReadWhileSettingsAreSaved`
  in `internal/host/settings_save_races_331_test.go` and
  `TestUpdater_ChannelChangedWhileCheckingForUpdates` in `internal/updater/updater_test.go`
  (`-race`).
