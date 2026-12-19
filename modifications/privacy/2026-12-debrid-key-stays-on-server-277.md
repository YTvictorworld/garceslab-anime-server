# The debrid API key stays on the server (#277)

Date: 2026-12
Files: `internal/database/models/models.go`, `internal/plugin/app_settings_keys.go`, `internal/database/models/debrid_settings_privacy.go`, `internal/handlers/status.go`, `internal/handlers/debrid.go`, `internal/handlers/settings.go`, `internal/plugin/debrid.go`, `internal/plugin/app_settings.go`, `internal/modules/extensions/application/extensionrepo/goja_plugin_types/plugin.d.ts`, `seanime-web/src/app/(main)/settings/_containers/debrid-settings.tsx`, `seanime-web/src/app/(main)/settings/_containers/debrid-settings-payload.ts`, `seanime-web/src/api/generated/types.ts`

## 2026-12 (the debrid API key stays on the server, #277)

- **The leak** (inherited from Seanime): `/status` (every signed-in client and profile, the TV
  included), `GET`/`PATCH /api/v1/debrid/settings`, the plugin API `$app.debrid.getSettings()`
  (debrid permission) and `$app.appSettings.get()` (after the user allows it) all gave out the
  debrid settings with the API key in clear.
- **No key out**: `models.DebridSettings` writes its JSON without `apiKey` (its own
  `MarshalJSON`), with `apiKeyConfigured` (true when a key is stored) instead, so no response,
  websocket event or log line can carry it. `ForClient()` gives the same copy for what doesn't go
  through JSON (the plugin's JavaScript value); `/status` and the debrid routes use it too.
- **Saving**: `KeepStoredApiKey` applies the rules to every save from a client or a plugin
  (`PATCH /debrid/settings`, `$app.appSettings.set/patch`, the getting-started screen): an empty
  or missing `apiKey` keeps the stored key, a new one replaces it, `clearApiKey: true` removes it.
- **Plugin prompts** (review): the settings' JSON hides the key, so `$app.appSettings.set(object)`
  built its prompt from a diff that couldn't see a new key or its removal ("no setting changes"),
  and that grant, cached for 3 minutes, let a second `set` remove the key without asking. Every
  plugin write of the key (`set`, `set` by path, `patch`) now names it in the prompt without the
  key ("debrid.apiKey = (new key, hidden)" / "(will be removed)"), and such a write is never
  covered by a cached grant.
- **Keys spelled exactly** (second review): the settings are decoded without regard to case, so
  `set("debrid.APIKEY", k)` or `patch({debrid: {APIKey: k}})` set the key while the prompt looked
  for `apiKey`: the prompt (and its websocket payload and trace log) showed the key and the grant
  was cached. A plugin's settings key that matches a field only when case is ignored is now
  refused before any prompt, in every section (`internal/plugin/app_settings_keys.go`), and the
  prompt wording and the "ask every time" rule also ignore case.
- **Web**: the debrid form never shows the key; it shows "API key configured" with a "Remove
  key" button, and the field replaces the key only when something is typed
  (`debrid-settings-payload.ts`).
- **API types**: `Models_DebridSettings.apiKey` is now optional (`apiKey?: string`, only sent
  by clients), plus `apiKeyConfigured: boolean` and `clearApiKey?: boolean`. The plugin type
  `$app.DebridSettings` has `apiKeyConfigured` instead of `apiKey`. The TV app never read or
  saved the key; its copy of `types.ts` picks the change up with its next sync.
- **Tests** (a fake key; each fails before the change): `internal/handlers/debrid_api_key_privacy_test.go`
  (`/status` for no client, web and TV, with and without a profile; GET and PATCH; empty keeps,
  new replaces, clear removes), `internal/plugin/debrid_api_key_privacy_test.go` (`getSettings`,
  `appSettings.get/set/patch`, the prompts and websocket events; `TestAppSettingsPromptsNameEveryDebridKeyChange`
  for the prompts, `TestAppSettingsRefuseCaseVariantsOfSettingKeys` and `TestDebridKeyPromptRulesIgnoreCase`
  for keys in another case),
  `internal/database/models/debrid_settings_privacy_test.go` (JSON with both libraries) and
  `seanime-web/.../debrid-settings-payload.test.ts`.
