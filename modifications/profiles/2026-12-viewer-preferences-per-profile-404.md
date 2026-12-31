# Each profile keeps its own viewing preferences; viewers edit their own profile (#404)

Date: 2026-12
Files: `internal/modules/profiles/`, `internal/core/profiles.go`, `internal/core/profiles_ports.go`, `internal/host/legacy.go`, `internal/host/migrate_databases.go`, `internal/host/subtranslate.go`, `internal/modules/library/webapi/anime_collection.go`, `internal/modules/library/webapi/anime_entries.go`, `internal/modules/system/webapi/status_profiles.go`, `internal/modules/debrid/webapi/debrid.go`, `internal/modules/playback/webapi/torrentstream.go`, `internal/modules/playback/application/debridstream/`, `internal/modules/playback/contracts/streams.go`, `internal/torrentstream/`, `seanime-web/src/app/(main)/_features/profiles/`, `seanime-web/src/app/(main)/settings/page.tsx`, `docs/features/profiles.md`

## 2026-12 (viewing preferences per profile and "My profile", part 1 of #101, #404)

- **Viewing preferences per profile** (`internal/modules/profiles/contracts/settings/settings.go`,
  `infrastructure/settings/`): Seanime keeps the anime card trailers, the episode availability
  and the torrent and debrid streaming preferences (auto-select, preferred resolution, include in
  library) as server settings, so one viewer's choice changed everyone's. Each profile now has
  its own; `/status`, `GET /settings`, `/debrid/settings` and `/torrentstream/settings` answer
  with the profile's values in the same fields, the stream starts (and "prepare the next
  episode") use the profile's resolution, and the library uses its choices. The global routes
  save these fields to the profile; without a profile they answer `403 PROFILE_REQUIRED` when
  one would change. Tests: `settings_test.go`, `viewer_settings_test.go`,
  `profile_resolution_test.go`, `streaming_in_library_test.go`,
  `internal/host/profiles_viewer_settings_test.go`.
- **One copy of the server's values** (`internal/modules/profiles/infrastructure/sqlite/schema.go`,
  migration `profiles` 3): every existing profile gets today's server values once (its own
  values stay); a new profile starts with them. Tests: `module_schemas_test.go`.
- **Your own profile** (`webapi/profiles.go`, `infrastructure/sqlite/service.go` `ChangePin`): a
  profile's name, avatar and PIN change only from its own session (`403 PROFILE_NOT_YOURS`); a
  PIN change needs the current PIN or a session opened with the PIN less than ten minutes ago
  (the TV's flow). Creating and deleting profiles, and removing a forgotten PIN, work as before.
  Tests: `change_pin_test.go`, `profiles_viewer_settings_test.go`.
- **Automatic translation shared** (`contracts/settings/player_shared.go`): the portal's
  `shared.autoTranslateSubtitles` and the TV's `tv.autoTranslateSubtitles` mirror each other.
- **Lost settings saves** (`infrastructure/settings`): a player preferences patch and a settings
  patch of one profile at the same time could lose one of them; both now go through one lock
  (`TestConcurrentSettingsAndPlayerPatchesKeepBoth`).
- **Web**: Settings → **Preferences** and **My profile**; Settings → Profiles edits only your
  own profile. See [Profiles](../../docs/features/profiles.md).
