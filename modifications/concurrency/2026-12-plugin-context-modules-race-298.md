# The plugin context's modules are refreshed without a data race (#298)

Date: 2026-12
Files: `internal/modules/extensions/application/plugin/`, `codegen/internal/type_prefixes.go`, `codegen/internal/type_prefixes_test.go`, `codegen/generated/public_structs.json`, `docs/development/codegen.md`

## 2026-12 (the plugin context's modules are refreshed without a data race, #298)

- **Plugin context modules** (`internal/modules/extensions/application/plugin/app_context.go`):
  the app gives the plugin API its modules again on every refresh (module refresh, settings
  save, library path change) with `SetModulesPartial`, while plugin code reads them when it calls
  the API. Seanime (as its global `GlobalAppContext`) wrote the fields with no lock: a data race
  under `-race`, and a plugin call could see a half-updated set. The modules are now an immutable
  snapshot behind an `atomic.Pointer`: `SetModulesPartial` copies the current snapshot, applies
  the non-nil fields and swaps the new one in (writers are serialized by a mutex only they take);
  plugin code reads it lock-free with `mods()`. A plugin callback never waits on a refresh, so it
  can't deadlock with one, and a check-then-call (an action that may be unset) reads the action
  once. Test: `app_context_race_test.go` (a plugin call concurrent with a refresh, under
  `-race`).
- **Codegen prefixes** (`codegen/internal/type_prefixes.go`): the plugin package and its prompt
  package had no TypeScript prefix, so their internal types were listed as `Anime`, `Storage`,
  `Manager`... in `codegen/generated/public_structs.json`. They now take `Plugin_` and
  `PluginPrompt_`, so a same-named type elsewhere can't clash. No TypeScript output changes (none
  of these types reaches it). See
  [docs/development/codegen.md](../../docs/development/codegen.md); tests in
  `type_prefixes_test.go`.
