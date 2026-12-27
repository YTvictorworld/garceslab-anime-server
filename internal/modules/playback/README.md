# Playback module

The playback module plays an episode: it starts and cancels the debrid streams (choosing the
release and its file, adding it to the debrid service, waiting for the link and handing it over,
one slot for the relayed stream and one per client for direct streams) and runs the players that
play them on the server side: the video core (the web's and the TV's player, `videocore`
websocket events), the native player, the media core (the one active playback session) and the
direct stream manager (byte serving with Range requests, attachments, subtitles), with the
Matroska parser. It also has the per-device manual progress tracking of the TV's direct play,
the viewer sessions' side of a stream start (a direct stream takes a viewing slot, a relayed one
the playback lane), the playlist manager and the transcoder (direct play and HLS transcoding of
local files). Refactor step S-15 moved it here without changing what it does: (a) split the
stream start into use cases (#235), (b) and (c) moved the code (#240), (d) the viewer sessions,
the playlist, the transcoder and the stream routes (#242), (e) the start as a state machine
(#266).

## Folders

- `module.go`: the wiring (only `internal/host` imports it). `New(Deps)` builds the players in the
  order `core` built them (video core, native player, media core with the video core as its only
  backend, direct stream manager), the debrid stream start, the transcoder and the viewer
  sessions' side. Its dependencies (logger, event managers, app database, torrent search, watch
  history, metadata provider, playback platform, the debrid provider factory, the releases
  services, the file cache, the viewer sessions registry and the lane) are still built by
  `core.NewApp`, so host passes a constructor (`newPlayback` in `internal/host/legacy.go`) through
  `core.ConfigOptions.NewPlayback` and gets the parts back in `core.PlaybackParts`, with
  `InstallViewerSessions` (core's `InstallProfilesRuntime` calls it) and `StartPlaylists` (core
  calls it once the torrent streams, still legacy, exist). `SetPorts` gives the routes what they
  need from `core.App` once it exists (the client identity, the access checks of the direct stream
  routes, the local files); host then adds the module to its modules (`internal/host/modules.go`).
  The mobile server gets the same wiring through `host.MobileConfigOptions` and
  `host.MobileModuleRoutes`.
- `contracts/` (package `playback`; import it as `playback "seanime/internal/modules/playback/contracts"`):
  the `Streams` contract (start, cancel, cancel for a client, the stream URLs, the slots, the
  direct-stream observer, the track preference hook), `DebridTorrents` (provider, torrents, file
  previews, local downloads), `DebridClient` (both) and their types. TypeScript names keep
  `DebridClient_`, as in `internal/debrid/client`.
- `contracts/matroska`: what the parser finds in a Matroska file (tracks, attachments, chapters,
  subtitle events, the subtitle formats) and the `Parser` interface the players keep in their
  playback info. TypeScript names keep `MKVParser_`.
- `domain/`: rules without network, database or clock. `startstream.go` is the stream start as
  the state machine of plan §4.6 bis (see "The stream start's states" below); `startpolicy.go`
  holds its waits (`StartPolicy`: the pause after adding, the file-list poll, stall, ceiling and
  read failures, the language wait's limit and stall) and decides when the language wait and the
  wait for a file list give up (`DownloadSnapshot.Moved`: what counts as download progress).
  The per-device playback decision of #100 (the plan of PR #371, `transcoder-implementation.md`)
  starts here: `codecs.go` names the containers, codecs and subtitle kinds (and maps Matroska
  codec ids to them), `codecprivate.go` reads the video's profile and bit depth from the track's
  CodecPrivate (avcC, hvcC, av1C), and `source.go` describes a file (`DescribeSource`: video,
  audio and subtitle tracks, bitrate, whether the Cues index the video densely enough to copy it
  and which subtitle tracks they index) from its Matroska header, which
  `infrastructure/matroska/source.go` maps (`SourceHeader`); never ffprobe over the network.
  `clientprofile.go` holds what a device plays (`ClientProfile`; the TV's `lg-webos` preset is a
  table on the server, a browser declares its own and `ResolveClientProfile` keeps only the names
  the server knows), `quality.go` the quality menu (Original, 1080p, 720p, 480p, Auto) and its
  encoded tiers, and `decide.go` the decision ladder: `DecidePath` tries the rungs direct →
  remux → audio → full in order (a `Ladder` of `Rung` functions, so a rung can be added) and
  returns the cheapest path with its reasons in plain words (`reasons.go`). It is not wired into
  the stream start yet.
- `application/debridstream`: the debrid stream start (was `internal/debrid/client`): `start_stream.go`,
  `cancel_stream.go`, `slots.go`, `language_wait.go`, the local download queue, the file previews.
  `start_run.go` records each start's steps in the domain's state machine. `ports.go` declares
  what it needs from the direct stream manager (`DirectStreams`) and the start's separate jobs:
  `TorrentMetadata` (one read of an added torrent's file list, ready or pending), `FilePicker`
  (choose the episode's file in a list) and `StreamLinkProvider` (the link), which
  `start_ports.go` adapts to the debrid provider; `contracts.go` gives the contract's types their
  old names inside it; `tunables.go` holds the retries tests shorten (they were package
  variables) and builds the start policy from the domain's defaults, the language wait's
  environment variable and the waits tests shorten.
- `contracts/mediastream` (TypeScript `Mediastream_`) and `contracts/videofile` (no prefix: `MediaInfo`,
  `Video`, `Audio`, …): what the transcoder answers, the media container of a local file and its
  media information (were in `internal/mediastream`; the transcoder port and the routes return them).
- `application/manualtracking`: the per-device manual tracking (was the helpers of
  `internal/handlers/profiles_viewers.go`).
- `application/viewersessions`: the viewer sessions' playback side. `Start` takes the slot (a
  direct stream a viewer session, a relayed one the lane), starts the debrid stream and frees the
  session if the start fails (`SlotError` is a refused slot: 409 or 400); `Cancel`; `Install`
  connects the registry to the lane (the relayed playback counts as a viewer, the capacity check)
  and to the debrid streams (an ended session cancels its debrid resolve, the debrid observer sets
  the title, the ready state, frees a failed start) and starts the registry's checks once. It was
  `HandleDebridStartStream`/`HandleDebridCancelStream` in `internal/handlers/debrid.go` and
  `installViewerSessions`/`onViewerSessionEnded` in `internal/core/profiles.go`.
- `application/playlist`: the playlist manager (was `internal/playlist`): it plays a playlist's
  episodes one after the other, on the clients' playlist events.
- `infrastructure/directstream`, `videocore`, `mediacore`, `nativeplayer`: the players (were
  `internal/<name>`). Their options and settings types are the player port's (`ports.go` there).
- `infrastructure/transcoder` (package `mediastream`, imported as `mediastream`): the transcoder
  (was `internal/mediastream`): direct play and HLS transcoding of local files, the extracted
  subtitles and fonts, behind the `Transcoder` port. `cassette/` is the HLS transcoder (sessions,
  ffmpeg pipelines, the quality ladder, hardware acceleration profiles) and `videofile/` reads the
  media information with ffprobe. cassette's sessions are found by a key (`SessionKey`,
  `cassette/source.go`; `Source` says what ffmpeg reads and names the session's folder), so
  several people can each have their own session and `CloseSession` ends one without touching
  the others (#100, step 5); the local-file routes keep one session per file path through
  `FileSource` and the path-based methods. `contracts.go` (in both) gives the contract's types
  their old names. The transcoding settings are cached in a `settings.Store` (`core.SettingsStores.Mediastream`,
  `db.Database.MediastreamSettingsStore`) that host creates; the transcoder keeps its own copy.
- `infrastructure/loopback`: where the server's own ffmpeg reads a debrid file (#100, step 6):
  a listener of its own on `127.0.0.1` and a random port (not the server's router), answering
  `/source/<sessionId>?k=<secret>` only to connections from this machine (their address, never a
  header) with the session's secret. The bytes come from the session's `Upstream`
  (`HTTPUpstream`: ranged GETs that wait on 429/5xx as `Retry-After` says, a few times) through a
  file cache on disk (`cache.go`: pieces in `<transcodeDir>/playback-sources/`, 512 MiB per
  session and 1.5 GiB for all, the least recently read first), so what one ffmpeg downloaded a
  moment ago is served to the next from disk; a 403/410 is
  remembered (`Failure`: `ErrSourceExpired`, the API's `SOURCE_EXPIRED`). The debrid link never
  reaches ffmpeg, and neither it nor the secret reaches a log line or an answer. A cassette
  `Source` with `Remote` set gives ffmpeg reconnect options and protocol and format whitelists.
  The upstream is read in chunks (8 MiB), so a reader that stops leaves little downloaded.
- The repackaging paths (#100, step 7): `cassette.CopySource` turns a remux or audio decision
  into a copy session (`Source.Copy`: the original quality only, its video copied; the audio
  copied or converted as the decision says) whose segments start on the keyframes the file's
  Cues index (`Source.Keyframes`, from `domain.SeekIndex.VideoCueTimes`), so no ffprobe reads a
  debrid file; `MediaInfoFromSource` gives the transcoder the file's description from its
  Matroska header.
- cassette's limits for playback sessions (#100, step 10): segments within a disk cap per session
  (1.5 GiB) and for all sessions (4 GiB), the oldest removed first, never the playing segment of
  any running pipeline of that quality or track, the next three or the one an ffmpeg just listed
  (`disk.go`); one `DiskBudget` is shared by the local files' transcoder and the playback
  sessions' converter (`mediastream.Repository`), so the 4 GiB hold for the whole server; a closed session's key is refused for
  10 minutes (`ErrSessionClosed`), so a late request can't start it again; a remote source
  without its keyframes fails (`ErrRemoteNeedsKeyframes`) instead of running ffprobe over the
  loopback URL; the variant playlists' target duration is the longest segment rounded up.
- `application/playbacksession` (#100, step 10): a browser's playback session. A start with
  `"playbackType": "browser"` takes a viewer session (`TakesViewerSession`, `LANES_FULL` past
  three), and once its link is ready goes through `choosing_path` (`domain/startstream.go`):
  `Choose` decides with the browser's profile and the quality (none: original on the LAN, Auto
  away), plays directly through the relay when it can (and the relay isn't serving another
  device), and otherwise opens a repackaging session on its own converter
  (`mediastream.Repository.PlaybackCassette`, CPU copies only) reading the file through the
  loopback source, starts its side channel (own playback id = the session id; seeks come from the
  player's events) and hands the player its playlist (`directstream.Manager.WatchHLS`). Until
  step 12 a converted path steps down to the original when it plays, else answers
  `CONVERSION_UNAVAILABLE`. A session ends on `DELETE`, with its viewer session, when the player
  closes, or after 60 s without requests (`GET` keeps it). Errors in plain words with their codes
  (`SOURCE_EXPIRED`, `SOURCE_UNREADABLE`, `SESSION_ENDED`); one decision log line per decision.
  Routes in `webapi/playback_sessions.go` (`/api/v1/playback/sessions/{id}`, `/api/v1/playback/hls/{id}/…`
  with the session's token, which the password check accepts for these paths only); adapters in
  `infrastructure/playbacksessions`; wiring in `playback_sessions.go`.
- The converted path's encoder (#100, step 12, `cassette/encoder.go`, `encode_source.go`):
  `VideoEncoder` with `NVENC()` (decoded and scaled on the GPU, `-hwaccel cuda` + `scale_cuda`,
  except H.264 10-bit, which NVDEC can't decode: decoded on the CPU, then `hwupload_cuda`) and
  `X264()` (libx264, only with `GARCESLAB_VIDEO_ENCODER=x264`, for CI and development); fixed 4 s
  segments with a keyframe forced on each boundary; `EncodeSource` builds a converted session
  from a `full` decision, its tiers fitted to the source's shape, a check before each ffmpeg (the
  budget's video memory). The local files' transcoder never encodes on the CPU any more: without
  a hardware encoder it offers only the original copied as it is (`ErrCPUEncodingDisabled`).
- `infrastructure/budget` (#100, step 12): the conversion budget. A conversion starts only when
  the GPU's self-check passed (a one-second NVENC encode at start and after each settings save;
  `GET /api/v1/playback/conversion` shows "Video conversion: ready (GPU, driver)" or why not),
  the owner's limit allows it (`maxSimultaneousConversions` in the transcoding settings, default
  2, 0 off, applied to the next conversion without a restart; one slot per session across tier
  switches), and the machine isn't too hot (the shared thermometer, `internal/shared/thermal`:
  no new conversion at 85/82 °C, again at 75/72; translation pauses earlier, at 82/80); each GPU
  ffmpeg waits for 400 MiB of free video memory (nvidia-smi). When a conversion can't start, the
  original plays with a notice if the device plays it, else the start waits up to 60 s in the
  queue, then `TRANSCODE_BUSY`, `SERVER_TOO_HOT` or `CONVERSION_UNAVAILABLE`.
- `infrastructure/playtoken` (#100, step 10): the playback sessions' link signer. A random
  secret made at each start (never the password or a constant, unlike the direct stream links'
  signer), tokens bound to the session id, the viewer's client id and the URL prefix, valid at
  most 12 h. `domain/network.go`: the default quality per network (original on the LAN, Auto on
  the tailnet and the internet; the security module classifies the request).
- `infrastructure/transcoder/sidechannel` (#100, step 9): subtitles while the server repackages
  or converts the video. HLS segments carry no subtitles, so a `Channel` reads the session's own
  file (a reader on its loopback source) with the Matroska parser and sends the same
  `subtitle-event` messages a direct stream sends (`Sink`: the native player's
  `SubtitleEventsWithGen`). Each `Seek` is a new generation read from the cue `Preroll` seconds
  earlier (`StartOffset`), sending every event still on screen from there; within a generation an
  event is sent once (`GetSubtitleEventKey`), and a newer generation stops the older reader.
- `infrastructure/matroska` (package `mkvparser`, imported as `mkvparser`): the Matroska parser
  (was `internal/mkvparser`); `contracts.go` gives the contract's types their old names.
- `webapi/playback_manager.go`: `POST /api/v1/playback-manager/sync-current-progress` and
  `.../manual-tracking/{start,cancel}` (were in `internal/handlers`; the file keeps its name, so
  the web's endpoint group `PLAYBACK_MANAGER` doesn't change).
- `webapi/debrid.go`: `POST /api/v1/debrid/stream/{start,cancel}` (were in
  `internal/handlers/debrid.go`). The file keeps that name so the web's group `DEBRID` keeps them;
  the debrid settings and the torrents on the account are still in `internal/handlers/debrid.go`
  (codegen allows that one split, see `docs/development/codegen.md`).
- `webapi/directstream.go`: `POST /api/v1/directstream/play/localfile`, `GET|HEAD
  /api/v1/directstream/stream`, `GET /api/v1/directstream/att/*`, `POST
  /api/v1/directstream/subs/convert-subs` (were `internal/handlers/directstream.go`, group
  `DIRECTSTREAM`). The access checks (who may consume media, strict filesystem paths) are the
  legacy middleware's, through `Ports`.

## The player port (`internal/player`)

Legacy code (core, the handlers, plugins, torrent streaming) uses the players through
`internal/player/ports.go`: `DirectStreams`, `Coordinator`, `Subscriber`, `VideoCore`,
`Transcoder` (S-15 (d): the transcoder's routes in `internal/handlers/mediastream.go`, the cache
clearing, plugins) and the options of the direct streams. The decision of when to transcode, per
device (#100), will be the module's domain; nothing of it exists yet. They sit next to the player types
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

- **S-15 (d)** (#242): the transcoder's package variables became values built in constructors:
  the keyframe cache is the cassette's (its `Destroy` already cleared it, so its lifetime was the
  cassette's), the ffprobe path guard (`ffprobeOnce`) is the media information extractor's
  `FFprobe`, shared with the keyframe fallback (the module builds one transcoder, so the path is
  still set once per process), the custom hardware profile patterns are built for each check (it
  runs once, when the transcoder starts), and the quality lists and the deleted pipeline head are
  functions. `WithDefaultExecutablePaths` is a method of `models.MediastreamSettings` (core's
  settings cache and the transcoder both use it). The old `internal/mediastream/transcoder`
  package, which nothing used (upstream replaced it with `cassette`), was removed. The dead mpv
  branches are gone: `shouldProcessMediaOnServer` (always true) and the playlist's
  `MpvCorePlayer` (every media core event comes from the video core). One bug fixed on the way, in
  its own commit: a settings save restarted the transcoder while the player's requests read it, a
  data race (#243; `settings_race_test.go`).

## The stream start's states (S-15 (e), #266)

Every debrid stream start walks the states of plan §4.6 bis, each step with a reason in plain
words (reasons never hold a link):

```
selecting → adding → downloading_in_debrid → choosing_file → waiting_link → ready
                              │                                   │
                              └──── cancelled / stalled / failed ──┘
```

| Today's step | State |
|---|---|
| taking the device's slot, the anime's information, auto-select or analysing the release picked by hand (its file, when the list is known) | `selecting` (refused for the slot: `cancelled`, "a newer start on this device replaced it" / "the device's viewing session ended") |
| "Adding torrent..." | `adding` (replaced meanwhile: `cancelled`) |
| "Downloading torrent..." / "Downloading the Spanish release…" | `downloading_in_debrid` |
| "Waiting for the release's files…", then "Downloading… 37%" on each read (a release added without its file list, #75) | `choosing_file` |
| asking the service for the link (TorBox answers only when the download ends) | `waiting_link`; a progress report ("Downloading torrent: 45%") goes back to `downloading_in_debrid` |
| the language wait gives up (#54) | `stalled`, then `adding` for the other release (a failed waited-for release goes straight to `adding`) |
| the download of a release added without its file list makes no progress for 45 s | `stalled`, then `failed` ("The download stopped: no progress for 45s (at 12%). Try another release."), or `adding` for the fallback of a language wait |
| "Checking stream file..." (a plugin asked) | `waiting_link` |
| "Ready to stream the file" | `ready`; the server's player can still fail after it (`failed`, #257) |

The states change nothing the app does: the same `debrid-stream-state` events go to the same
clients, the slots, the viewer sessions, the relayed lane and its start-failed notifier work as
before (the characterization goldens of both the stream start and the routes pass as recorded on
`main`). A move the rules don't allow is only logged ("Unexpected stream start step"). The states
aren't sent anywhere yet.

## TODO (after S-15)

- Behaviour changes that plan §4.6 bis describes and the refactor left out, each its own `fix` or
  `feat` PR if wanted: a stall cutoff for the link step's download (the file-list wait has its
  own; the language wait keeps its limit), the download progress and a Cancel button on the TV (from the states),
  auto-select's "metadata pending" candidates (#74).
- The transcoder's routes (`internal/handlers/mediastream.go`) and the debrid settings and account
  torrent routes (`internal/handlers/debrid.go`) into `webapi/` with their access checks.
- The per-device transcoding decision (#100): the pure decision is in `domain/` (`DecidePath`); the
  use case that runs it at the stream start, behind the `Transcoder` port, is still to come.

## Routes moved from the legacy handlers

- `webapi/web.go` and the files it serves (S-19 (b), #344): the transcoder (`mediastream.go`), the video core, the playlists and torrent streaming, moved from `internal/handlers` with their file names. `WebHandler` serves them; the module root exposes them as `Web` (`NewWeb`), mounted by `internal/host` on both servers. The playlists get the anime entry and the episode collection from the library and catalog routes through ports.

## Tables in seanime.db

The playback module owns `mediastream_settings` in seanime.db and holds the code of the torrent
streaming tables (`torrentstream_settings`, `torrentstream_histories`, owner
`parked/torrentstream` in `schema_versions` and `table_owners.txt`: the torrent streaming routes
and the debrid streams that use the history are this module's). The code is
`infrastructure/sqlite` (`Store`, with the `TorrentstreamHistory` model) since refactor step S-19
(c); `database.go` registers the tables (both owners, version 1).
