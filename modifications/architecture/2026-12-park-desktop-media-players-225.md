# The desktop media players and manual tracking are parked (#225)

Date: 2026-12
Files: `internal/parked/mediaplayers/`, `internal/mediaplayers/` (removed), `internal/library/playbackmanager/` (removed), `internal/handlers/mediaplayer.go` (removed), `internal/handlers/playback_manager.go`, `internal/handlers/routes.go`, `internal/handlers/local_security.go`, `internal/directstream/manager.go`, `internal/directstream/stream.go`, `internal/core/app.go`, `internal/core/config.go`, `internal/core/modules.go`, `internal/core/anilist.go`, `internal/core/profiles.go`, `internal/host/parked.go`, `internal/host/run.go`, `internal/debrid/client/stream.go`, `internal/debrid/client/repository.go`, `internal/torrentstream/`, `internal/playlist/manager.go`, `internal/nakama/`, `internal/plugin/playback.go`, `internal/plugin/app_context.go`, `codegen/internal/type_prefixes.go`, `codegen/generated/`, `seanime-web/src/api/generated/`, `internal/extension_repo/goja_plugin_types/app.d.ts`, `seanime-web/src/app/(main)/settings/_components/mediaplayer-settings.tsx`, `seanime-web/src/app/(main)/settings/_components/playback-settings.tsx`, `seanime-web/src/app/(main)/entry/_lib/handle-play-media.ts`, `seanime-web/src/app/(main)/_features/anime-library/_containers/play-random-episode-button.tsx`, `docs/architecture/overview.md`

## 2026-12 (refactor step S-16c, #225)

Playing episodes in a desktop media player on the server's computer (mpv, VLC, MPC-HC, IINA), the
desktop playback manager that tracked them and its global manual tracking are switched off. Direct
streams always open in the built-in player (video core); "MpvPrism" no longer sends them to the
mpv core. The TV keeps working: direct play, debrid and torrent streaming, continue-watching and
its per-device tracking of direct play.

- **Removed** (Seanime code, kept under the git tag `before-parking` and in the commit before this
  change): `internal/mediaplayers/*`, `internal/library/playbackmanager`,
  `internal/handlers/mediaplayer.go`, `core.App.PlaybackManager`, `MediaPlayer`,
  `MediaPlayerRepository`, `ConfigOptions.NewProgress` and the desktop player branches of
  `debrid/client`, `torrentstream`, `playlist`, `nakama` and `plugin`.
- **`internal/parked/mediaplayers`** (the skeleton, see its `README.md`): `contracts/` keeps the
  `Player` and `ManualTracking` interfaces, `PlaybackStatus` and the hook event types (generated
  names unchanged: `MediaPlayer*Event`, `PlaybackManager_*`); `module.go` is the switched-off
  implementation (`ErrParked`) that `internal/host` lists; `webapi/mediaplayer.go` and
  `webapi/playback_manager.go` keep the nine routes (`/media-player/start`, `/playback-manager/play`,
  `play-random`, `next-episode` GET and POST, `autoplay-next-episode`, `start-playlist`,
  `playlist-next`, `cancel-playlist`), which answer `501` with code `feature_parked`.
- **Still working:** `/playback-manager/manual-tracking/start`, `/manual-tracking/cancel` and
  `/sync-current-progress` for a client with a viewer session (Garceslab Anime phase 2, the TV's
  direct play). Without viewer sessions they answer `501` (the global tracking is parked).
- **`directstream`** (Seanime code): `GetPlaybackTarget` is always the video core and an unknown
  target falls back to the video core (it was the mpv core); `SetPlaybackTarget` is removed. The
  mpv core stays reachable only when asked for explicitly, until S-15. Test
  `TestDirectStreamAlwaysOpensTheVideoCore`.
- **Asking for the desktop player anyway** fails with the parked error: a debrid or torrent stream
  with the playback type `default`, a playlist that plays local files with the desktop player
  (test `TestPlaylistManagerDesktopMediaPlayerIsParked`), a Nakama stream without the built-in
  player. Nakama's watch party player follows only the mediacore coordinator.
- **Plugins:** `ctx.playback` and `ctx.mpv` keep their functions; each throws "Desktop media
  players: this feature is parked in Garceslab Anime" (test `TestPlaybackFunctionsAreParked`).
  The hooks stay in `internal/hook` and never fire.
- **Settings:** `models.Settings.MediaPlayer` loads and saves as before; nothing reads the desktop
  player parts.
- **Codegen:** new prefix rows (`parked/mediaplayers` without a prefix, as `mediaplayer` had none;
  `parked/mediaplayers/contracts/playbackmanager` as `PlaybackManager_`). Every generated name is
  the same; some declarations move inside their files.
- **Web** (Seanime code): the "Desktop media player" choices of Video Playback and the player
  cards of the Desktop Media Player settings are disabled with the "Coming soon" tooltip (auto
  play next episode stays); "Play random anime" is disabled; playing a downloaded file with the
  desktop player says it's coming soon instead of calling the parked route.
