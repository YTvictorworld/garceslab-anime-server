# The extension repository and its routes move into the extensions module (#269)

Date: 2026-12
Files: `internal/modules/extensions/` (`module.go`, `contracts/repository.go`, `application/extensionrepo/` (was `internal/extension_repo/`), `webapi/extensions.go` (was `internal/handlers/extensions.go`), `webapi/handler.go`), `internal/plugin/prompt/` (was `internal/extension_repo/prompt/`), `internal/handlers/routes.go`, `internal/handlers/extensions_ports.go`, `internal/core/app.go`, `internal/core/config.go`, `internal/core/extensions.go`, `internal/core/modules.go`, `internal/events/websocket.go`, `internal/host/`, `mobile/mobile_test.go`, `codegen/`, `seanime-web/src/api/generated/`, `docs/`, `AGENTS.md`

## 2026-12 (refactor step S-18b (a), #269)

Nothing changes for people using the app, for extensions or for plugins: the same routes, JSON
answers, plugin API, hooks and generated TypeScript, locked by a characterization test recorded on
`main` first (`internal/host/extensions_characterization_test.go`).

- **Moved with `git mv`** (Seanime code): `internal/extension_repo` to
  `internal/modules/extensions/application/extensionrepo` (package name kept, with its tests and
  `goja_plugin_types/`), its `prompt` package to `internal/plugin/prompt` (the plugin API uses it,
  and moves next), and the extension route handlers to the module's `webapi/extensions.go`.
- **Wiring:** `core.NewApp` builds the module through `ConfigOptions.NewExtensions` (host, also on
  mobile) and keeps the repository as the `extension.Repository` contract; host mounts the
  module's routes, whose legacy checks come in as ports (`handlers.PrivilegedExtensionManagementGuard`,
  `handlers.ContextClientID`, the `ManageExtensions` feature).
- **Small changes the architecture test asks for** (modules have no package variables): the plugin
  permission challenges live in the route handler instead of a package map; the `$arrayOf` slice
  type cache is gone (`reflect.SliceOf` caches them); the JS name exception map is a `switch`.
- **Codegen:** the module's prefix row no longer covers every package (exact rows for the root and
  `webapi`, `Extension_` for `contracts`, `ExtensionRepo_` for the repository); the frozen
  package-name table loses `extension_repo`. Same 449 declarations in `types.ts`; `app.d.ts`,
  `hooks_template.ts`, `endpoints.ts` and `plugin-events.ts` identical.
- **Fixed on the way** (own commits, with regression tests): the background update check raced
  with the extension list (unlocked update data, a first-load signal cleared from another
  goroutine) and never stopped (it stops on core's cleanup now); granting plugin permissions or
  pinning a tray without saved plugin settings wrote into a shared package-level default; the
  websocket event manager changed its connection list without the senders' lock
  (`internal/events/websocket.go`).
