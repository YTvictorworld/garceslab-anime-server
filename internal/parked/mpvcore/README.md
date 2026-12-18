# The mpv core, "MpvPrism" (parked)

**Parked** in refactor step S-16c (b) (#51, PR 3 of the grouped refactor), after the desktop media
players (#225, `internal/parked/mediaplayers`): switched off, with only this skeleton left. It only
ran inside the desktop app (Electron, parked too), and since #226 direct streams always open in
the video core, so nothing used it.

## What it did

- **The mpv core** (`internal/mpvcore/`): with the "MpvPrism" setting on, the desktop app played
  direct streams in an embedded libmpv player instead of the web player. The server sent it
  `mpvcore` WebSocket events (open, watch, pause, seek, tracks, skip data, InSight) and turned its
  events (`MpvCore_ClientEventType`) into the mediacore coordinator's player events, through an
  adapter registered as the `mpvcore` backend, so continuity, progress and playlists worked the
  same as with the video core. For that target `directstream` let libmpv probe and demux the file
  itself (no server-side Matroska parsing or subtitle stream).
- **InSight**: character details from Jikan for the player's character panel
  (`GET /api/v1/mpvcore/insight/character/:malId`). The video core has its own InSight route,
  which the TV uses and which stays.

## What is left

- `contracts/`: the `InSight` interface and the types the web compiles against
  (`MpvCore_ClientEventType`, `MpvCore_ServerEvent`, `MpvCore_InSightData`,
  `MpvCore_InSightCharacter`, `MpvCore_InSightCharacterDetails`, `MpvCore_InSightSegment`), with the
  same TypeScript names.
- `module.go`: the switched-off implementation (`InSight()` returns `ErrParked`) and the module
  `internal/host` lists, which mounts the route.
- `webapi/mpvcore.go`: the route (web group `API_ENDPOINTS.MPVCORE`); it answers `501` with
  `{"error": "MpvCore: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
- Still in the tree on purpose: `player.TargetMpvCore`, `directstream.PlaybackTargetMpvCore` and
  the `mpvcore` WebSocket client event type. No backend is registered for that target and nothing
  chooses it (`directstream.Manager.GetPlaybackTarget` always answers the video core); the
  lifecycle tests of `directstream` and the playlists use it with a test backend. They go when
  `directstream` moves into the playback module (S-15 (c)).
- The "MpvPrism" setting (`mediaPlayer.mpvPrismEnabled`) still loads and saves; the web already
  shows the MpvCore choice disabled ("Coming soon", #226). The web's `_features/mpv-core/` only
  mounts in the desktop app.
- No tables.

## TODO to bring it back

Future work: [#143](https://github.com/YTvictorworld/garceslab-anime-server/issues/143) (with the
desktop media players; all parked features:
[#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. Decide whether a desktop app (#140) comes back; without it there is no embedded mpv.
2. Make the mpv core an adapter behind the playback module's player port (as the video core will
   be), registered by `internal/host`, with tests against a fake mpv client.
3. Bring back the server-side choice of the target ("MpvPrism") per device, not as a global
   setting.
4. Make the route answer again, enable the web's MpvCore choice, and remove the mpv core from the
   parked list in `docs/architecture/overview.md`.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`; the latest version is in the commit before this pull request):

- `internal/mpvcore/` (`mpvcore.go`, `adapter.go`, `insight.go`, `types.go`, `mpvcore_test.go`).
- `internal/handlers/mpvcore.go` and its route in `internal/handlers/routes.go`.
- The wiring in `internal/core/modules.go` (`MpvCore`, its adapter in the mediacore coordinator,
  its settings) and `internal/core/app.go`.
