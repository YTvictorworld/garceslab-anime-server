# Plugin reloads run the new code, and late results or listener changes no longer crash (#285)

Date: 2026-12
Files: `internal/goja/goja_bindings/chromedp.go`, `internal/plugin/ui/chromedp.go`, `internal/goja/goja_runtime/goja_runtime_manager.go`, `internal/modules/extensions/application/extensionrepo/goja_plugin.go`, `internal/modules/extensions/application/extensionrepo/goja_base.go`, `internal/modules/extensions/application/extensionrepo/external.go`, `internal/plugin/storage.go`, `internal/plugin/videocore.go`, `internal/events/websocket_mock.go`, `docs/development/testing.md`

## 2026-12 (plugin reload races, #285)

- **`ctx.chromeDP` in the plugin UI** (`internal/plugin/ui/chromedp.go`, `internal/goja/goja_bindings/chromedp.go`):
  Seanime sent its results to a channel nothing read, so the promises never settled, and a
  result after the plugin was unloaded panicked on the closed channel. The results now run as
  UI scheduler jobs (`NewChromeDPWithScheduler`) and are dropped after `Close`; the channel path
  orders its sends with `Close`. Tests: `chromedp_test.go`, `chromedp_close_test.go`.
- **Runtime pools per load** (`internal/goja/goja_runtime/goja_runtime_manager.go`, `goja_plugin.go`,
  `goja_base.go`, `external.go`): extension providers never deleted their pool, and a reload got
  the old pool back (old code). `reloadExtension` deleted the pool by ID in a goroutine that could
  run after the next load. Each load now creates and deletes its own pool, and plugin hooks run on
  their own load's pool (`TestPluginHooksRunOnTheirOwnLoadsRuntimes`). Tests: `goja_reload_pool_test.go`,
  `goja_runtime_manager_test.go`.
- **A panic while loading a plugin** (`goja_plugin.go`): `NewGojaPlugin` returned no error; it
  does now. Test: `goja_plugin_panic_test.go`.
- **`$storage`** (`internal/plugin/storage.go`): the state was shared per plugin ID, so the
  cleanup of a previous load stopped the next load's watchers; it belongs to one load now. Two
  watches of the same key at once lost one; the watcher list is changed under a lock, and a
  watcher's send and close are ordered. A plugin's unload closes its runtime pool before its
  storage, and a runtime of an unloaded load (a late hook) no longer registers a storage state
  that nothing would stop. Tests: `storage_reload_test.go`, `storage_watch_race_test.go`,
  `storage_after_stop_test.go`, `goja_plugin_late_storage_test.go`.
- **`ctx.videoCore` listeners** (`internal/plugin/videocore.go`): `removeEventListener` closed a
  listener's channel while the player event goroutine could send to it (data race, possible
  crash); adding a listener twice for the same event left the old one's goroutine running. Test:
  `videocore_listener_race_test.go`.
- **Fake websocket manager** (`internal/events/websocket_mock.go`, test code): sends under the
  subscriber's lock. Test: `websocket_mock_test.go`.
