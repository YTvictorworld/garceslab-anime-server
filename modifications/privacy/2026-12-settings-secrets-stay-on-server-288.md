# Saved passwords and API keys stay on the server (#288)

Date: 2026-12
Files: `internal/database/models/models.go`, `internal/database/models/settings_privacy.go`, `internal/database/models/models_helper.go`, `internal/database/db/settings.go`, `internal/database/db/nakama.go`, `internal/handlers/status.go`, `internal/handlers/settings.go`, `internal/handlers/mal.go`, `internal/core/app.go`, `internal/plugin/app_settings.go`, `seanime-web/src/lib/server/settings-secrets.ts`, `seanime-web/src/lib/server/settings.ts`, `seanime-web/src/app/(main)/settings/_components/secret-setting-field.tsx`, `seanime-web/src/app/(main)/settings/page.tsx`, `seanime-web/src/app/(main)/settings/_components/mediaplayer-settings.tsx`, `seanime-web/src/app/(main)/settings/_containers/nakama-settings.tsx`, `seanime-web/src/app/(main)/_features/video-core/video-core-preferences.tsx`, `seanime-web/src/app/(main)/_features/nakama/nakama-manager.tsx`, `seanime-web/src/app/(main)/_hooks/use-server-status.ts`, `seanime-web/src/app/(main)/mal/auth/callback/_page.tsx`, `seanime-web/src/api/generated/types.ts`

## 2026-12 (the other passwords and keys of the settings stay on the server, #288)

The owner's rule: server-side secrets are never sent to devices, the web or plugins. #277 did it
for the debrid API key; this does the same for the rest.

- **The leak** (inherited from Seanime): the VLC password, the subtitle translation API key, the
  qBittorrent and Transmission passwords and the two Nakama passcodes were in `/status` (every
  signed-in client and profile, the TV included), `GET`/`PATCH /api/v1/settings`, the "settings"
  websocket event and, after the user allowed it, `$app.appSettings.get()`. VLC, the torrent
  clients and Nakama are parked, but their saved passwords were still sent.
- **No secret out**: `MediaPlayerSettings`, `TorrentSettings` and `NakamaSettings` write their JSON
  without the secret (their own `MarshalJSON`, `settings_privacy.go`) and with a `...Configured`
  flag instead (`vlcPasswordConfigured`, `vcTranslateApiKeyConfigured`,
  `qbittorrentPasswordConfigured`, `transmissionPasswordConfigured`, `hostPasswordConfigured`,
  `remoteServerPasswordConfigured`). `Settings.ForClient()` is the same copy for what doesn't go
  through JSON; `/status`, `GET /settings` and the "settings" events use it too.
- **Saving**: every client and plugin saves the settings without the secrets, so
  `Database.UpsertSettings` applies `Settings.KeepStoredSecrets` to every save (the settings
  form, `/settings/path`, `/settings/media-player`, `/settings/auto-downloader`, getting started,
  plugins, the Nakama helper): an empty or missing value keeps the stored one, a new value
  replaces it, the `clear...` flag (`clearVlcPassword`, `clearVcTranslateApiKey`,
  `clearQbittorrentPassword`, `clearTransmissionPassword`, `clearHostPassword`,
  `clearRemoteServerPassword`) removes it. A save without a section keeps its secrets too. The
  media-player and auto-downloader routes and `UpsertNakamaSettings` changed the cached settings
  in place; they now save a changed copy, so the stored secrets can be read back (and readers are
  not raced).
- **Server-side use**: the server still reads the real values (the translator gets
  `VcTranslateApiKey` from the saved settings, `InitOrRefreshModules` hands them on).
- **Logs**: `vcTranslateApiKey` was missing from `Settings.GetSensitiveValues`, so the log viewer
  didn't hide it; it does now.
- **Plugin prompts**: as for the debrid key (#277), every plugin write of one of these secrets
  (`set` by path, `set` of a section or of the whole object, `patch`) names it in the prompt
  without its value ("mediaPlayer.vlcPassword = (new value, hidden)" / "(will be removed)"),
  asks every time (no cached grant), and a value that isn't a string is never shown either. The
  `...Configured` flags never show up as a change. Keys in another case were already refused in
  every section (`app_settings_keys.go`).
- **MyAnimeList**: `POST /api/v1/mal/auth` answered the signing-in client with the access and
  refresh tokens. The web's callback page only checked that a token came back, so the answer is
  now `{authenticated, expires_in}` (`MalAuthResponse`); the tokens stay in the database.
- **Extension user config** (`GET /api/v1/extensions/user-config/{id}`): left as it is. The
  extension manifest's config fields are only `text`, `switch` and `select`: nothing marks a
  field as secret, so there is no field the server could mask without guessing.
- **Web**: each of these fields starts empty and shows "configured" with a "Remove" button
  (`SecretSettingField`); leaving it empty keeps the saved value (`settings-secrets.ts`). The
  Nakama manager shows whether a passcode is set instead of the passcode, and the unused
  `useNakamaHMACAuth` hook (it signed tokens with the passcode) is gone.
- **API types**: the six secrets are optional (`vlcPassword?: string`, only sent by clients), plus
  the `...Configured` and `clear...` fields. `MalAuthResponse` is `{authenticated, expires_in}`.
  The TV app never reads these fields or the MAL tokens; its copy of `types.ts` picks the change
  up with its next sync.
- **Tests** (fake secrets; each fails before the change, except the check that the server still
  uses them): `internal/handlers/settings_secrets_privacy_test.go` (`/status` and
  `GET /settings` for no client, web and TV, with and without a profile; every save route keeps,
  replaces and removes), `internal/handlers/mal_auth_privacy_test.go`,
  `internal/plugin/settings_secrets_privacy_test.go` (`appSettings.get/set/patch`, the prompts,
  websocket events and log), `internal/database/db/settings_secrets_test.go` (empty saves keep
  the secrets across a database reopen; no write to the cached sections under `-race`),
  `internal/database/models/settings_privacy_test.go` (JSON with both libraries) and
  `seanime-web/src/lib/server/settings-secrets.test.ts`.
