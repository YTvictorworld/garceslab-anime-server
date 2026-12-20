# The plugin storage test waits for the last value the plugin writes (#349)

Date: 2026-12
Files: `internal/modules/extensions/application/extensionrepo/goja_plugin_test.go`

## 2026-12 (test ordering, #349)

- **`TestGojaPluginStorage` waited for the wrong value** (`internal/modules/extensions/application/extensionrepo/goja_plugin_test.go`):
  the test waited until `expectedValue3` appeared, but the same timer callback writes
  `finalTheme` and `keysBeforeClear` after it, so on a busy machine the assertions could run
  before those writes. It now waits for `keysBeforeClear`, the last value the callback writes.
  Test-only change; no runtime code changed.
