# The plugin API moves into the extensions module (#295)

Date: 2026-12
Files: `internal/modules/extensions/application/plugin/` (was `internal/plugin/`, with `ui/` and `prompt/`), `internal/modules/extensions/infrastructure/sqlite/`, `internal/modules/extensions/module.go`, `internal/modules/extensions/application/extensionrepo/`, `internal/core/app.go`, `internal/core/config.go`, `internal/core/modules.go`, `internal/core/profiles.go`, `internal/core/profiles_attribution.go`, `internal/database/db/errors.go`, `internal/host/legacy.go`, `internal/archtest/legacy_allowlist.txt`, `codegen/`, `seanime-web/src/api/generated/types.ts`, `docs/`, `AGENTS.md`

## 2026-12 (refactor step S-18b (b), #295)

Nothing changes for people using the app or for plugins: the same plugin API, hooks, permissions,
prompts and generated TypeScript, locked by characterization tests recorded on `main` first (the
JavaScript surface a plugin with every permission sees, the UI components, the `$storage` rows,
and the tables that became functions).

- **Moved with `git mv`** (Seanime code): `internal/plugin` (with `ui/`, package `plugin_ui`, and
  `prompt/`) to `internal/modules/extensions/application/plugin`, package names kept.
- **No global app context:** `plugin.GlobalAppContext` is gone. The extension repository builds
  the plugin app context and passes it to the plugins and providers it loads (`NewGojaPlugin`, the
  provider constructors and `ShareBinds` take it). Core gives it the app's modules as before, at
  the same moments, through `core.ExtensionsParts.SetPluginModules` (`core.PluginModules`, passed
  on field by field by `internal/host`); its first values now come right after the module is
  built, before anything uses the plugin API.
- **No package variables** (the architecture test's rule for modules): the `$storage` registry and
  the stopped-load markers (#285) are fields of the app context; the profile a plugin acts for
  (profiles-hook) comes from app context fields that core sets from the profiles runtime; the UI
  component props, webview slots, cron macros and settings roots are functions; the DOM
  sanitizer's names are switches and its lowercase buffers local arrays (no package pool).
- **No GORM in the plugin API:** `$storage` reads and writes `plugin_data` through a port the
  module's `infrastructure/sqlite` implements (same queries and errors); the silenced-media check
  uses `db.IsRecordNotFound`. The archtest exception `gorm internal/plugin gorm.io/gorm` is
  deleted (13 → 12).
- **Codegen:** rows keep the prefixes (none for `plugin` and `prompt`, `PluginUI_` for the UI); the
  frozen package-name table loses `plugin_ui`. Same 449 declarations in `types.ts` (only the
  `PluginUI_` section moves); `app.d.ts`, `hooks_template.ts`, `endpoints.ts` and
  `plugin-events.ts` identical.
