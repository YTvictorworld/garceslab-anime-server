# Subtitle and audio languages, skip filler and the time zone are shared by the TV and the web (#393)

Date: 2026-12
Files: `internal/modules/profiles/contracts/settings/`, `internal/modules/profiles/infrastructure/settings/player.go`, `internal/modules/profiles/webapi/profiles_player.go`, `internal/core/profiles.go`, `internal/host/subtranslate.go`, `internal/modules/playback/application/debridstream/track_probe.go`, `seanime-web/src/app/(main)/_features/profiles/`, `seanime-web/src/lib/storage/other-tabs.ts`, `seanime-web/src/app/(main)/_features/video-core/video-core.atoms.ts`, `seanime-web/src/app/(main)/_features/media-core/media-core-preferences.ts`, `docs/features/profiles.md`

## 2026-12 (shared player preferences, #393; one profile per tab, #390)

- **Shared section** (`internal/modules/profiles/contracts/settings/player_shared.go`): a
  profile's player preferences had one section per device (`tv`, `web`). Four settings are now
  kept once per profile in a `shared` section and apply on both: the subtitle and audio
  languages, "Skip filler and recaps" and the time zone (TV field names). A profile saved before
  gets them once from the device sections (a real choice over a current default over a previous
  one, `player_shared_defaults.go`, then the TV's copy); when read, the `tv` section carries a
  copy for TV apps that read only `tv`; an older TV's first copy (its snapshot, sent when its
  section has none of its settings) only fills missing shared values; a leftover private key
  from earlier test builds (`garceslabInternal`) is ignored and never shown to clients; values older TV apps and old web tabs still write in their own section
  change the shared value when they really changed. The subtitle-aware
  auto-select (`internal/core/profiles.go`) and the subtitle translation
  (`internal/host/subtranslate.go`) read the shared languages. Tests in
  `player_shared_test.go`, `infrastructure/settings/player_test.go`,
  `internal/host/profiles_phase4_test.go`, `internal/host/subtranslate_test.go`,
  `internal/core/profiles_track_preference_test.go`.
- **Web** (`seanime-web/src/app/(main)/_features/profiles/profile-player-prefs-sync.tsx`,
  `profile-shared-prefs.ts`): with profiles on, the web player reads and writes those four in
  `shared` and leaves them out of its `web` section, and never takes them from the browser's
  storage (it may be another profile's); without profiles nothing changes. Tests in
  `profile-shared-prefs.test.ts`.
- **One profile per tab** (`seanime-web/src/lib/storage/other-tabs.ts`): Seanime's player
  settings in localStorage follow other tabs' changes; with a profile in the tab they follow
  only the tabs on the same profile (announced on a BroadcastChannel), so a tab on another
  profile can't change and save this profile's settings (#390). Tests in
  `other-tabs.test.ts`.

See [docs/features/profiles.md](../../docs/features/profiles.md#shared-player-preferences).
