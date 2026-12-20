# The hook manager and the JavaScript helpers move into the extensions module (#324)

Date: 2026-12
Files: `internal/modules/extensions/contracts/hook/` (was `internal/hook`, with `hooktest/`), `internal/modules/extensions/application/gojautil/` (was `internal/util/goja`; `runtime_lock.go`, `doc.go`), `internal/modules/extensions/application/gojaruntime/goja_runtime_manager.go`, `internal/modules/extensions/application/gojabindings/` (`fetch.go`, `chromedp.go`), `internal/modules/extensions/application/extensionrepo/` (`goja.go`, `goja_base.go`, `goja_plugin.go`), `internal/modules/extensions/application/plugin/app_context.go`, `internal/catalog/anilist_platform/anilist_platform.go`, the trigger sites that read the hook manager (`hook.OrNone`), `codegen/internal/type_prefixes.go`, `docs/`, `AGENTS.md`

## 2026-12 (refactor step S-18b (e), #324)

Nothing changes for people using the app, for extensions or for plugins: the same hooks run in the
same order with the same events, `fetch`, ChromeDP and timers behave as before, and the plugin
types (`hooks_template.ts`, `plugin-events.ts`, `app.d.ts`) and the generated web and TV types are
identical.

- **No package-level hook manager left:** Seanime's hooks always had a global manager; S-18b (d)
  (#306) passed the manager in and left a deprecated fallback for tests. Now the plugin test
  helper (`InitTestPlugin`) gives the plugin and the AniList platform it builds its own manager,
  and the fallback is removed (`hook.SetGlobalHookManager`, `hook.LegacyGlobal`,
  `hook.OrLegacyGlobal`, `NewAnilistPlatform` without a manager, the helper's `SetupHooks`).
  Code built without a manager (tests only) triggers on `hook.OrNone`, a nil manager whose hooks
  run nothing, as the untouched fallback did.
- **`internal/hook` → `internal/modules/extensions/contracts/hook`** (`git mv`, package name
  `hook` kept): in the contracts because other modules and legacy code trigger hooks. A codegen
  row keeps its types without a TypeScript prefix.
- **`internal/util/goja` → `internal/modules/extensions/application/gojautil`** (`git mv`,
  package name kept), without its package variable: the per-runtime lock registry (Seanime had
  none; added in #64 as a package-level `sync.Map`) is a `RuntimeLocks` owned by the runtime
  manager (`goja_runtime.Manager.RuntimeLock(vm)`), whose locks are passed to `BindFetch`,
  `BindChromeDP` and `ShareBinds`. Same lock for the same runtime, freed with it.
- **Unchanged:** the hook lifecycle fixes (#283, #290), the fetch redirect guard (#305), the
  plugin timer queue (#307), the plugin app context's modules snapshot (#300).
