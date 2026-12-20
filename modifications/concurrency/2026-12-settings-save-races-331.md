# More values a settings save replaces are read safely (#331)

Date: 2026-12
Files: `internal/core/app.go`, `internal/core/settings_refs.go`, `internal/core/modules.go`, `internal/host/run_windows.go`, `internal/updater/updater.go`, `internal/updater/announcement.go`, `internal/updater/selfupdate.go`, `internal/handlers/releases.go`, `internal/database/db/settings.go`, `internal/database/db/nakama.go`, `internal/handlers/settings.go`, `docs/development/testing.md`, `docs/architecture/overview.md`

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
- **A torrent streaming settings save no longer adds a cleanup** (Seanime code,
  `internal/core`): `InitOrRefreshTorrentstreamSettings` added "shut the torrent streaming down"
  to the app's cleanups on every call (startup, AniList login and every torrent streaming
  settings save), so the list grew with each save and the shutdown ran once per save when the
  server stopped. It is now added once (`sync.Once`). Regression test:
  `TestTorrentstreamSettingsSaveAddsItsCleanupOnce` in
  `internal/host/settings_save_races_331_test.go`.
- **Nobody can change the settings another one is reading** (Seanime code,
  `internal/database/db`): `Database.GetSettings` returned the cached value itself, the same one
  `core.App` keeps as the settings in use and every other caller held, so a caller that changed
  what it got changed the settings for everyone while they read them. `GetSettings` now returns
  a copy that shares no section or list with the cache, and `UpsertSettings` caches a copy of
  what it saves (the caller keeps its own value). The settings characterization tests
  (`internal/database/db/settings_characterization_test.go`,
  `internal/host/settings_characterization_test.go`) now lock that the cache, `App.Settings()`
  and the saved value are separate copies. Regression tests: `TestGetSettingsReturnsAValueTheCallerOwns`
  (`-race`) and `TestUpsertSettingsKeepsItsOwnCopy` in
  `internal/database/db/settings_copy_331_test.go`. `CloneSettings` (the copy the database row and
  the client's settings get) is built on the same copy, so it no longer shares the other sections
  either; `TestCopySettingsSharesNothingWithTheOriginal` (`settings_copy_guard_test.go`) fails if a
  section or list added later is not copied.
  The returned value, the cache and the database row hold the same settings
  (`TestUpsertSettingsReturnsAndCachesWhatItSaved`; until #337 it checked that the gorm column
  default of Discord's `RichPresenceUseMediaTitleStatus` reached them, see
  [the #337 entry](../settings/2026-12-discord-media-title-status-sticks-337.md)).
