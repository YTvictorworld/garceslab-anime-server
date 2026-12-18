# Playback module

The playback module plays an episode: it starts and cancels the debrid streams (choosing the
release and its file, adding it to the debrid service, waiting for the link and handing it over,
one slot for the relayed stream and one per client for direct streams) and runs the players that
play them on the server side: the video core (the web's and the TV's player, `videocore`
websocket events), the native player, the media core (the one active playback session) and the
direct stream manager (byte serving with Range requests, attachments, subtitles), with the
Matroska parser. It also has the per-device manual progress tracking of the TV's direct play.
Refactor step S-15 moved it here without changing what it does: (a) split the stream start into
use cases (#235), (b) and (c) moved the code (#240).

## Folders

- `module.go`: the wiring (only `internal/host` imports it). `New(Deps)` builds the players in the
  order `core` built them (video core, native player, media core with the video core as its only
  backend, direct stream manager) and the debrid stream start. Its dependencies (logger, event
  managers, app database, torrent search, watch history, metadata provider, playback platform, the
  debrid provider factory, the releases services) are still built by `core.NewApp`, so host passes
  a constructor (`newPlayback` in `internal/host/legacy.go`) through `core.ConfigOptions.NewPlayback`
  and gets the parts back in `core.PlaybackParts`. `SetPorts` gives the routes what they need from
  `core.App` once it exists; host then adds the module to its modules (`internal/host/modules.go`).
- `contracts/` (package `playback`; import it as `playback "seanime/internal/modules/playback/contracts"`):
  the `Streams` contract (start, cancel, cancel for a client, the stream URLs, the slots, the
  direct-stream observer, the track preference hook), `DebridTorrents` (provider, torrents, file
  previews, local downloads), `DebridClient` (both) and their types. TypeScript names keep
  `DebridClient_`, as in `internal/debrid/client`.
- `contracts/matroska`: what the parser finds in a Matroska file (tracks, attachments, chapters,
  subtitle events, the subtitle formats) and the `Parser` interface the players keep in their
  playback info. TypeScript names keep `MKVParser_`.
- `application/debridstream`: the debrid stream start (was `internal/debrid/client`): `start_stream.go`,
  `cancel_stream.go`, `slots.go`, `language_wait.go`, the local download queue, the file previews.
  `ports.go` declares what it needs from the direct stream manager (`DirectStreams`); `contracts.go`
  gives the contract's types their old names inside it; `tunables.go` holds the waits and retries
  tests shorten (they were package variables).
- `application/manualtracking`: the per-device manual tracking (was the helpers of
  `internal/handlers/profiles_viewers.go`).
- `infrastructure/directstream`, `videocore`, `mediacore`, `nativeplayer`: the players (were
  `internal/<name>`). Their options and settings types are the player port's (`ports.go` there).
- `infrastructure/matroska` (package `mkvparser`, imported as `mkvparser`): the Matroska parser
  (was `internal/mkvparser`); `contracts.go` gives the contract's types their old names.
- `webapi/playback_manager.go`: `POST /api/v1/playback-manager/sync-current-progress` and
  `.../manual-tracking/{start,cancel}` (were in `internal/handlers`; the file keeps its name, so
  the web's endpoint group `PLAYBACK_MANAGER` doesn't change).

## The player port (`internal/player`)

Legacy code (core, the handlers, plugins, torrent streaming, the playlist, the transcoder) uses
the players through `internal/player/ports.go`: `DirectStreams`, `Coordinator`, `Subscriber`,
`VideoCore` and the options of the direct streams. They sit next to the player types
(`internal/player/types.go`, `Player_…`) and not in the module's contracts because those types
hold local files and library entries (`LocalFile`, `anime.Episode`), which no contract can carry
yet (the same reason the library's playlist store stays in `internal/library/entries`). They move
into `contracts/player` when those become module types.

## What changed inside, and why

Nothing that the app does. To follow the module rules:

- **No package-level variables** (archtest `globals`): the debrid client's track preference hook
  became `SetTrackPreference`; its download retries, language-wait stall, pending files poll and
  rename seam are each repository's `tunables` (zero value: the old defaults); the direct stream
  manager keeps its own CDN proxy client (built on first use) and the hop-by-hop header list is a
  function; the parser's extension tables and SSA keys are functions and the cluster ID a constant;
  the video core's InSight URLs are constants, the subtitle tag patterns became `stripDelimited`
  (same result as the regular expressions, tested against them) and the player answer timeout is
  a field.
- **The desktop mpv core target is gone** (`player.TargetMpvCore`, `PlaybackTargetMpvCore`): the
  mpv core is parked (`internal/parked/mpvcore`) and nothing chose it. The generated type
  `Player_Target` is now `"videocore"` only; neither the web nor the TV uses it.
- **Unexported fields of `TrackInfo`** that the parser sets became `ParserContentEncodings` and
  `ParserDefaultDuration` (still `json:"-"`), since the type is now in another package.
- **The InSight route** asks the video core through `InSightCharacterInfo`, and codegen lists
  `videocore.InSightCharacterDetails` among the extra types (the handler can't import the module's
  infrastructure, so codegen couldn't find the type through the file's imports).

## TODO (S-15 (d) and (e))

- Take the viewer-session logic out of `HandleDebridStartStream` and the viewer-session ↔ debrid
  glue out of `internal/core/profiles.go` (`installViewerSessions`, `onViewerSessionEnded`) into
  `application/` (one use case with the manual tracking).
- Move `internal/playlist` into the module; `internal/mediastream` as the `Transcoder` adapter,
  with its settings cache in a `settings.Store` (#205 follow-up).
- The debrid and direct stream routes into `webapi/`.
- The start as the state machine of plan §4.6 bis (`domain/startstream.go`).
- Remove the dead mpv branches (`shouldProcessMediaOnServer` is always true now; the playlist's
  `MpvCorePlayer`).
