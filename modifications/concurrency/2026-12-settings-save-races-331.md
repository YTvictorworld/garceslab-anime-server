# More values a settings save replaces are read safely (#331)

Date: 2026-12
Files: `internal/core/app.go`, `internal/core/settings_refs.go`, `internal/core/modules.go`, `internal/host/run_windows.go`

## 2026-12 (settings save, #331)

- **The tray icon's "Open library" reads the library folder safely** (Seanime code,
  `internal/core`): `App.LibraryDir` was a plain field that every settings save
  (`InitOrRefreshModules`) wrote while the tray icon read it. It is now an atomic pointer, read
  with `LibraryDir()`. Regression test: `TestLibraryDirReadWhileSettingsAreSaved` in
  `internal/host/settings_save_races_331_test.go` (`-race`).
