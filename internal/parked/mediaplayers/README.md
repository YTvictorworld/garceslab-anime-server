# Desktop media players and manual tracking (parked)

**Parked** in refactor step S-16c (#51, #225): switched off, with only this skeleton left. The
server runs headless in Docker, so nobody plays episodes on the server's screen: the TV and the web
play in their own player (the video core), and the TV follows the progress of its direct play with
its own per-device tracking.

## What it did

- **Desktop media players** (`internal/mediaplayers/`): played an episode (a local file or a stream
  URL) in mpv, VLC, MPC-HC or IINA on the server's computer, and read where the playback was
  (mpv and IINA through their IPC socket, `mpvipc`; VLC and MPC-HC through their web interface).
  `mediaplayer.Repository` chose the player from the media player settings, tracked the playback
  (a local file or a stream, with retries) and published events.
- **Desktop playback manager** (`internal/library/playbackmanager/`): listened to those events,
  found the episode (the local file and its list entry, or the streamed anime), sent the playback
  state to the web (`playback-manager-progress-*` events), updated the progress at the end
  ("auto update progress"), offered the next episode (auto play next), played a random unwatched
  episode, and fed playlists, Nakama watch parties and plugins (`ctx.playback`).
- **Global manual tracking** (`manual_tracking.go` of the playback manager): for an episode opened
  in an external player link on the user's device, the server counted the time itself, sent
  `playback-manager-manual-tracking-*` events, and "Update progress now" saved the episode as
  watched. One tracking for the whole server: a second device cancelled the first one's.
- **"MpvPrism"**: with that setting on, direct streams opened in the mpv core of the desktop app
  instead of the web player. Direct streams now always open in the video core
  (`directstream.Manager.GetPlaybackTarget`); the mpv core itself (`internal/mpvcore`) waits for
  refactor step S-15.
- Plugins could call `ctx.playback` (play, stream, pause, seek, listen to events, manual tracking,
  next episode) and `ctx.mpv` (open a file in mpv and talk to its IPC socket), and register seven
  hooks (`onLocalFilePlaybackRequested`, `onStreamPlaybackRequested`, `onPlaybackBeforeTracking`,
  `onPlaybackLocalFileDetailsRequested`, `onPlaybackStreamDetailsRequested`,
  `onMediaPlayerLocalFileTrackingRequested`, `onMediaPlayerStreamTrackingRequested`).
- Routes: `POST /api/v1/media-player/start` and the playback manager routes (`play`,
  `play-random`, `next-episode` (GET and POST), `autoplay-next-episode`, `start-playlist`,
  `playlist-next`, `cancel-playlist`, and the global part of `manual-tracking/start`,
  `manual-tracking/cancel` and `sync-current-progress`).

## What is left

- `contracts/`: the `Player` port that mpv, VLC, MPC-HC and IINA were adapters of, the
  `ManualTracking` interface, the `PlaybackStatus` the players reported, and the hook event types
  (`hook_events.go`, and `playbackmanager/hook_events.go` for the playback manager's, generated as
  `PlaybackManager_*`). The hooks are still defined in the hook manager (`internal/modules/extensions/contracts/hook`), so plugins that register
  them keep loading; they never fire.
- `module.go`: the switched-off implementation (`Player()` and `ManualTracking()` return
  `ErrParked`) and the module `internal/host` lists, which mounts the routes.
- `webapi/mediaplayer.go` and `webapi/playback_manager.go`: the nine routes (web groups
  `API_ENDPOINTS.MEDIAPLAYER` and `API_ENDPOINTS.PLAYBACK_MANAGER`); each answers `501` with
  `{"error": "Desktop media players: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
- **Still working, not parked:** `POST /api/v1/playback-manager/manual-tracking/start`,
  `.../manual-tracking/cancel` and `.../sync-current-progress` stay working (in the playback
  module since S-15 (c): `internal/modules/playback/webapi/playback_manager.go`), because the TV's direct play uses them: a client with a
  viewer session (Garceslab Anime phase 2, `internal/profiles/sessions`) gets its own tracking and
  its own "watching" mark. Only without viewer sessions (no profiles) do they answer `501` with
  `{"error": "Manual progress tracking: this feature is parked in Garceslab Anime", ...}`.
  With viewer sessions, `sync-current-progress` from a client that tracks nothing answers `404`
  "nothing is being tracked on this device".
- **Settings still work:** `models.Settings.MediaPlayer` (`MediaPlayerSettings`: default player,
  paths, sockets, arguments, "MpvPrism", and the video core options that live there too, such as
  the screenshot folder and the subtitle translation endpoint) loads and saves as before, and
  `PATCH /api/v1/settings/media-player` still saves it. Nothing reads the desktop player parts.
- Plugins: `ctx.playback` and `ctx.mpv` still have their functions; each throws
  "Desktop media players: this feature is parked in Garceslab Anime".
- Asking for the desktop player anyway fails with the parked error: a debrid or torrent stream with
  the playback type `default` (refused by `/debrid/stream/start` and `/torrentstream/start` with
  `501` before any work is done), a playlist that plays local files with the desktop player, and a
  Nakama stream without the built-in player. The web shows the "Desktop media player" choices of
  Video Playback, the player cards of the Desktop Media Player settings and "Play random anime"
  disabled ("Coming soon"); playing a downloaded file with the desktop player says it's coming
  soon. A stored `default` choice is read as the external player link (for downloaded media, only
  when media streaming is off on the device), and streams fall back to the external player link,
  or to the built-in player in Denshi when no link is set.
- **The web's external player link stays** (opening a stream in an app on the user's device): the
  browser plays debrid streams that way, the server side is the same one the TV's direct play
  uses, and its manual tracking goes to the per-device tracking of viewer sessions.
- No tables.

## TODO to bring it back

Future work: [#143](https://github.com/YTvictorworld/garceslab-anime-server/issues/143) (all parked features: [#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. Decide whether playing on the server's computer (or in a desktop app, #140) is wanted at all.
2. Make each player an adapter of `contracts.Player` behind a player port of `playback` /
   `library`, so progress is tracked the same way for every player (the mediacore coordinator does
   it for the video core today).
3. Write progress through the library module's `Progress` contract
   (`internal/modules/library/contracts`), with the profile of the playback, instead of the
   platform.
4. Bring back progress tracking with tests against a fake player (no real mpv or sample video in
   CI); the old tests needed both.
5. Decide whether the global manual tracking is still needed next to the per-device tracking of
   viewer sessions; if it is, make it per client.
6. Bring back the guard that kept custom player executables and arguments to trusted requests
   (`guardPrivilegedMediaPlayer`; `isPrivilegedMediaPlayer` is still in
   `internal/handlers/local_security.go`).
7. Make the routes answer again, enable the web's controls, and remove the desktop media players
   from the parked list in `docs/architecture/overview.md`.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`; the playback manager was later moved to `internal/library/playbackmanager` in
S-17c, so the latest version is in the commit before this pull request):

- `internal/mediaplayers/` (`mediaplayer/`, `mpv/`, `mpvipc/`, `vlc/`, `mpchc/`, `iina/`).
- `internal/library/playbackmanager/` (`playback_manager.go`, `progress_tracking.go`,
  `manual_tracking.go`, `play_random_episode.go`, `playlist.go`, `utils.go` and their tests).
- `internal/handlers/mediaplayer.go`, `internal/handlers/playback_manager.go` and their routes in
  `internal/handlers/routes.go`.
- The wiring in `internal/core/modules.go` (`MediaPlayerRepository`, `PlaybackManager`,
  `SetPlaybackTarget` from "MpvPrism") and `internal/core/app.go`.
- The desktop player branches of `internal/debrid/client/stream.go`, `internal/torrentstream/`,
  `internal/playlist/manager.go`, `internal/nakama/` (`share.go`, `watch_party_*.go`) and
  `internal/plugin/playback.go`.
- The web (still in the tree, disabled where it reaches the parked routes):
  `seanime-web/src/app/(main)/_features/progress-tracking/` (only opens on server events, which
  the desktop players no longer send), `settings/_components/mediaplayer-settings.tsx`,
  `settings/_components/playback-settings.tsx`, `entry/_lib/handle-play-media.ts` and
  `_features/anime-library/_containers/play-random-episode-button.tsx`.
