# Plugin reloads leave no goroutines or JavaScript VMs behind (#271)

Date: 2026-12
Files: `internal/goja/goja_bindings/fetch.go`, `internal/goja/goja_bindings/chromedp.go`, `internal/hook/hook.go`, `internal/events/websocket_mock.go`, `internal/modules/extensions/application/extensionrepo/goja_plugin.go`, `internal/plugin/store.go`, `internal/plugin/videocore.go`, `internal/testutil/leakcheck/`, `docs/development/testing.md`

## 2026-12 (plugin reload leaks, #271)

- **`fetch` and ChromeDP** (`internal/goja/goja_bindings/fetch.go`, `chromedp.go`): Seanime
  started one goroutine per JavaScript runtime that waited for results on a channel nothing ever
  closed, so it ran forever once a pool dropped the runtime (ChromeDP's also kept the runtime in
  memory). The goroutine that has the result now delivers it itself, under the runtime's lock or
  as a scheduler job. Tests in `fetch_leak_test.go` and `chromedp_leak_test.go`.
- **Unbound hooks** (`internal/hook/hook.go`): `Unbind` left the removed handler in the slice's
  spare capacity, which kept an unloaded plugin in memory; it uses `slices.Delete` now. Test:
  `hook_leak_test.go`.
- **Plugin unload and failed loads** (`internal/modules/extensions/application/extensionrepo/goja_plugin.go`):
  the goroutine waiting for the plugin's UI now also ends on a normal unload; a plugin whose code
  or init fails is unloaded like any other (its scheduler, UI, hook pool and the hooks its init
  registered are gone; in Seanime they kept running, and the next load reused its pool); the list
  of hooks to unbind and the plugin's storage are guarded by locks (data races when the UI crashes
  during init and when hooks create runtimes during an unload). Tests in
  `goja_plugin_leak_test.go`.
- **`$store.watch`** (`internal/plugin/store.go`): a new watch of a key stops the watcher it
  replaces (its goroutine stayed), and cancelling after an unload or a value set during one no
  longer panics. Tests in `store_leak_test.go`.
- **`ctx.videoCore` listeners** (`internal/plugin/videocore.go`): they stop, and the player
  subscription ends, when the plugin unloads. Test: `videocore_leak_test.go`.
- The fake websocket manager closes a subscription like the real one
  (`internal/events/websocket_mock.go`), and `internal/testutil/leakcheck` counts goroutines and
  freed objects for these tests. See
  [Plugin reloads leave nothing running](../../docs/development/testing.md#plugin-reloads-leave-nothing-running-271).
