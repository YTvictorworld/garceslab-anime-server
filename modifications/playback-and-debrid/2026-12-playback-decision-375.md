# Playing any stream on any device: the playback decision (#375)

Date: 2026-12
Files: `internal/matroska/types.go`, `internal/matroska/parser.go`, `internal/modules/playback/README.md`, `internal/modules/playback/contracts/matroska/metadata.go`, `internal/modules/playback/infrastructure/matroska/mkvparser.go`, `internal/modules/playback/infrastructure/matroska/source.go`, `internal/modules/playback/domain/`, `internal/modules/playback/infrastructure/transcoder/cassette/`, `internal/modules/playback/infrastructure/loopback/`, `internal/shared/logging/redact_error.go`, `internal/pgs/pgs.go`, `internal/modules/playback/infrastructure/transcoder/sidechannel/`, `internal/modules/security/`, `internal/modules/playback/infrastructure/playtoken/`, `internal/modules/playback/infrastructure/transcoder/videofile/`, `internal/modules/playback/application/`, `internal/modules/playback/infrastructure/directstream/`, `internal/modules/playback/infrastructure/playbacksessions/`, `internal/modules/playback/webapi/`, `internal/modules/playback/contracts/streams.go`, `internal/modules/playback/module.go`, `internal/host/`, `Dockerfile`, `.github/workflows/ci.yml`, `scripts/image-smoke.sh`

## 2026-12 (playback: describing a file and choosing how it plays on each device, #375)

- **The parser keeps the track each seek index entry points to**
  (`contracts/matroska/metadata.go`, `infrastructure/matroska/mkvparser.go`): Seanime's
  `CueInfo` had only the time and the cluster position; it now also has the cue's track
  (`CueTrack`, not sent to clients; the EBML reader's `Cue.Track` in `internal/matroska` is
  widened from 8 to 64 bits for it), so the server knows whether the Cues index the video densely
  enough to copy it into HLS segments and whether they index a subtitle track. New code next to
  it: `infrastructure/matroska/source.go` maps the parsed header to the new source description
  of `domain/source.go`, with the video's profile and bit depth read from CodecPrivate by
  `domain/codecprivate.go` (issue #100, the plan of PR #371, step 3). Tests in
  `domain/codecprivate_test.go`, `domain/source_test.go`, `infrastructure/matroska/source_test.go`
  and the generated test videos' check (`fixtures_test.go`, `MEDIA_FIXTURES=1`).
- **Choosing per device how a file plays** (new, `domain/clientprofile.go`, `quality.go`,
  `decide.go`, `reasons.go`; the module's `README.md`): the TV's capability preset as a table on
  the server and a browser's declared profile; the quality menu and its encoded tiers (1080p
  6 Mbps, 720p 3 Mbps, 480p 1.2 Mbps, Auto); and the decision ladder direct → remux → audio →
  full, which returns the cheapest path that plays, with reasons in plain words (step 4 of the
  plan). Not wired into the stream start yet: Seanime's behaviour doesn't change. Tests in
  `domain/clientprofile_test.go`, `quality_test.go`, `decide_test.go`.
- **The HLS transcoder's sessions are found by a key, not by the one file being played**
  (`infrastructure/transcoder/cassette/`: `cassette.go`, `session.go`, `tracker.go`,
  `pipeline.go`, new `source.go`; the module's `README.md`): Seanime's cassette kept one session
  per file path, and its client tracker followed paths. A session now has a key and a source
  (what ffmpeg reads, the folder its segments go to); `CloseSession` ends one session and leaves
  the others running, so several people can each be repackaged or converted at once (step 5 of
  the plan). The local-file routes behave as before: their key is the file's path
  (`FileSource`), through the same path-based methods. Tests in
  `cassette/multi_session_test.go` (run with `-race -count=20`); the existing cassette tests are
  unchanged apart from the session map's key.
- **ffmpeg reads debrid files through the server's own loopback source** (new
  `infrastructure/loopback/`; `internal/util/http/filestream.go`,
  `internal/shared/logging/redact_error.go`, `infrastructure/transcoder/cassette/` `source.go`,
  `session.go`, `pipeline.go`, `keyframe.go`): a listener bound to `127.0.0.1` that serves a
  session's debrid file to ffmpeg with ranged requests, a per-session secret and a check of the
  connection's own address, through Seanime's file cache (`FileStream.CachedUntil` is new: what
  is downloaded is served from disk and only the rest is fetched); an expired link is remembered
  as `SOURCE_EXPIRED`. Seanime's cassette now gives a remote input reconnect options and protocol
  and format whitelists, and its ffmpeg and ffprobe error text goes through `RedactText` (ffmpeg
  names its input), which also hides a `k=` query value now (step 6 of the plan). Tests in
  `loopback/server_test.go`, `cassette/remote_input_test.go`,
  `internal/shared/logging/redact_playback_test.go`.
- **Repackaging debrid streams, seeking without downloading the whole file** (Seanime's
  cassette: `session.go`, `source.go`, new `copy_source.go`; `domain/source.go`, new
  `domain/codecstring.go`; `.github/workflows/ci.yml`, `docs/development/test-videos.md`): a
  cassette session can be given its keyframes (the file's Cues) instead of reading them with
  ffprobe over the whole file, and be a copy session (only the original quality, the video
  copied whatever its codec, the audio as planned); `CopySource` builds one from a remux or audio
  decision (step 7 of the plan). The loopback source reads the upstream in 8 MiB chunks, so a
  seek downloads little. Tests in `cassette/copy_source_test.go` and, with real ffmpeg on the
  generated test videos, `cassette/copy_paths_fixtures_test.go` (CI's Media fixtures job).
- **Fixes from the review of steps 5–7** (Seanime's cassette: `source.go`, `pipeline.go`,
  `keyframe.go`, `tracker.go`, `cassette.go`; `infrastructure/loopback/`): ffmpeg and ffprobe
  reading the loopback source run without any proxy setting (ffmpeg sends an http input,
  127.0.0.1 included, through the proxy `http_proxy` names, and the URL holds the session's
  secret); Seanime's client tracker forgets a session once it is closed (its maps grew with
  every random session key); the loopback source refuses a ranged answer that starts at another
  offset than asked (it would be cached at the wrong place), asks the service for the file's
  size without holding the session's lock (one request for all the readers waiting), and
  answers a connection from another machine with the same 404 as an unknown session, without a
  log line. Tests in `cassette/remote_input_test.go`, `cassette/multi_session_test.go`,
  `loopback/server_test.go`.
- **Image subtitles from untrusted files can't crash or exhaust the server** (Seanime's PGS
  decoder `internal/pgs/pgs.go`; `infrastructure/matroska/mkvparser.go`): the decoder allocated
  a bitmap of whatever size an object segment said (up to 65535 × 65535, 4 GiB from 11 bytes),
  kept growing an object's data and the objects it remembered without limit, and shared one
  palette between every image it returned. It now refuses objects over 1920 × 1080 or empty
  ones, caps an object's data at the worst case of a full-size bitmap (and never sizes a buffer
  from the declared length past it), compositions at 64 objects, the bitmaps one packet may
  decode at 16 and the objects it remembers at 64 (forgotten at each new epoch), and gives each
  image its own palette. It also read an object's continuation segments as if they repeated the
  first one's length, width and height, dropping 7 bytes of bitmap from each: an object over one
  segment (a large sign) came out garbled; continuation data now starts right after the
  sequence flag. The Matroska parser inflates a compressed subtitle packet up to 16 MiB (a zlib
  bomb is skipped) and samples its PGS warnings (step 8 of the plan, before PGS read from a
  stream reaches the new subtitle side channel). Tests in `internal/pgs/pgs_test.go` (the
  generated test videos' known bitmaps, split objects, the limits, two fuzz targets) and
  `infrastructure/matroska/subtitle_limits_test.go`.
- **Subtitles keep working while the server repackages or converts the video** (new
  `infrastructure/transcoder/sidechannel/`; the module's `README.md`, `.github/workflows/ci.yml`,
  `docs/development/test-videos.md`): HLS segments carry no subtitles, so a side channel reads
  the session's file with Seanime's Matroska parser (unchanged) and sends the native player's
  `subtitle-event` messages, a generation per seek, each event once per generation (step 9 of
  the plan). Not wired into a stream yet. Tests in `sidechannel/sidechannel_test.go` and, on a
  generated file read through the loopback source, `sidechannel/fixtures_test.go` (CI's Media
  fixtures job).
- **Home, tailnet or internet, and links signed for one viewer** (new
  `security/webapi/network.go` and `security.RequestNetwork`; new `infrastructure/playtoken/`,
  `domain/network.go`; the modules' `README.md`): the server classifies a request's address as
  LAN, tailnet or internet (the default playback quality: original at home, Auto away; no access
  rule changes), and signs the playback sessions' links with a random secret per start, bound to
  the session, the viewer's client id and the URL prefix, for at most 12 h, instead of Seanime's
  link signer (a public constant without a server password, 24 h, any viewer). First part of
  step 10 of the plan. Tests in `security/webapi/network_test.go`, `playtoken/signer_test.go`,
  `domain/network_test.go`.
- **Fixes from the review of steps 8–9** (`internal/pgs/pgs.go`, `infrastructure/loopback/`,
  `infrastructure/matroska/mkvparser.go`, `infrastructure/transcoder/sidechannel/`,
  `infrastructure/transcoder/videofile/`, Seanime's cassette `source.go`): an object's declared
  data length sized its buffer, so thousands of 14-byte segments declaring 16 MiB each cost
  seconds of CPU per packet: the length now only bounds what the object's segments may carry
  (more is refused, and a length over the cap too), the buffer grows with the data, and a packet
  holds at most 256 object segments. An expired link found by the loopback source's size request
  is remembered before the readers waiting for it wake. The Matroska parser logs a subtitle read
  stopped on purpose (a seek closes its reader) at debug level. Side channels of one playback can
  share their generation counter (the player drops a lower generation). One function builds the
  proxy-free environment of every ffmpeg the transcoder runs on a loopback URL (the attachments'
  extraction too), and the ffprobe library, which can't be given one, refuses loopback URLs.
  Image subtitle objects over 1920 × 1080 are refused: Blu-ray subtitles (UHD ones too) are drawn
  at 1080p; a fan-made 4K .sup muxed into a release would show no image subtitles. Tests in
  `pgs_test.go` (a crafted packet's allocations and time), `loopback/server_test.go`,
  `sidechannel/sidechannel_test.go`, `videofile/loopback_env_test.go`.
- **Repackaged streams keep within their disk space and never start again once closed**
  (Seanime's cassette: `cassette.go`, `session.go`, `pipeline.go`, `segment.go`, `playlist.go`,
  `settings.go`, `source.go`, new `disk.go`): segments are kept within 1.5 GiB per session and
  4 GiB for all (the oldest go first, never the one playing, the next three or the one an ffmpeg
  just listed; a removed segment is made again on request); a session closed with `CloseSession`
  is refused for 10 minutes instead of being started again by a late request; a remote source
  without its keyframes fails instead of running ffprobe on the loopback URL; and the variant
  playlist's `EXT-X-TARGETDURATION`, always 4 in Seanime, is the longest segment rounded up
  (segments copied from a file can last up to 15 s; at least 4, so short segments are listed as
  before). Second part of step 10 of the plan. Tests in `cassette/disk_test.go`,
  `cassette/multi_session_test.go`, `cassette/remote_input_test.go`,
  `cassette/playlist_target_test.go`.
- **Browsers get a repackaged stream when they can't play the file as it is** (new
  `application/playbacksession/`, `infrastructure/playbacksessions/`, `webapi/playback_sessions.go`,
  `playback_sessions.go`; Seanime's debrid stream start `application/debridstream/`
  (`start_stream.go`, `language_wait.go`, `slots.go`, `ports.go`, `repository.go`, new
  `browser_start.go`), viewer sessions `application/viewersessions/viewersessions.go`, direct
  stream manager (new `infrastructure/directstream/hls_watch.go`, `ports.go`), transcoder
  repository (new `infrastructure/transcoder/playback_cassette.go`), `domain/startstream.go`,
  `contracts/streams.go`, new `contracts/clientprofile.go`, `module.go`, the security module's password check and
  `internal/host/legacy.go`, `mobile.go`): a start with `"playbackType": "browser"`, its
  capability profile and quality takes a viewer session, chooses its path once the link is ready
  (`choosing_path`), plays directly through Seanime's relay when it can, and otherwise plays a
  playback session that repackages the file or converts its audio, with its subtitles, links
  signed for its viewer, plain errors and a decision log; old clients' starts are unchanged (the
  start goldens pass as they were; only the route lists gained the new routes). Third part of
  step 10 of the plan. Tests in `playbacksession/service_test.go`,
  `debridstream/browser_start_test.go`, `viewersessions/browser_slot_test.go`,
  `domain/startstream_test.go`, `webapi/playback_sessions_test.go`,
  `security/webapi/server_auth_playback_test.go` and, with real ffmpeg,
  `playbacksessions/fixtures_test.go`.
- **Fixes from the review of step 10** (`application/playbacksession/`, `application/debridstream/`
  `browser_start.go` and `start_stream.go`, `application/viewersessions/viewersessions.go`, new
  `contracts/relay_claim.go`, `internal/modules/profiles/application/sessions/sessions.go`): a
  session's patches run one after the other (no data race, no leaked converter session), a session
  is complete before it is published, plain retryable codes for a request that raced with a patch
  or a converter failure; a browser that plays directly takes Seanime's relayed lane (so a TV's
  start through the relay is refused instead of replacing its stream, and two browsers can't both
  play directly), and the registry counts a profile's lane and its own viewer session as one slot;
  the start's viewer session id and relay claim reach the choice (the link step runs on its own
  context). Tests in `playbacksession/service_test.go`, `debridstream/browser_start_test.go`,
  `viewersessions/browser_slot_test.go`, `sessions/sessions_test.go`.
- **Image subtitles cost time in proportion to their data** (`internal/pgs/pgs.go`): an object
  whose run-length data is shorter than 3 bytes per line is refused before its bitmap is
  allocated (a 15-byte object declaring 1920 × 1080 made a full bitmap), and a packet decodes at
  most two full-size bitmaps. Decoding now costs a few milliseconds per full-size bitmap made of
  at least 3 KiB of data (about a third of a second of CPU per MiB of crafted data, measured,
  against about 26 s before). Tests in `pgs_test.go`.
- **Smaller fixes from the review of step 10** (`internal/host/routes.go`, Seanime's cassette
  `disk.go`, `session.go`, `cassette.go`, the transcoder repository, `infrastructure/playtoken/`,
  `webapi/playback_sessions.go`, the plan's VPS notes): playback session requests are left out of
  the request log (their `?token=`); one disk budget for both converters (the total cap is the
  server's); a reused segment is protected by the pipeline that serves it; a late segment of a
  destroyed session isn't accounted again; the HLS route has the media consumption check of the
  direct stream; the token signer's comment says what the client id binding guarantees.
- **The server image runs on Debian with a video converter that can use the GPU**
  (`Dockerfile`, new `scripts/image-smoke.sh`, `.github/workflows/ci.yml`,
  `docs/development/dependencies.md`, `docs/getting-started/self-hosting-webos.md`): the runtime
  moves from Alpine to `debian:trixie-slim` (NVIDIA's driver libraries need glibc) and Alpine's
  ffmpeg is replaced by jellyfin-ffmpeg 8.1.3-2, pinned by version and sha256 per architecture,
  whose NVENC needs API 12.0 (driver 520.56.06 or newer), so it opens on the mini PC's driver 595;
  `/usr/bin/ffmpeg` and `/usr/bin/ffprobe` link to it, so the settings' paths don't change. Same
  user, folders, healthcheck and command; the image grows from 230 MB to 447 MB (step 11 of the
  plan). Checked by the image smoke test in CI's Docker job (the Matroska demuxer, HLS and
  MPEG-TS muxers, AAC, libx264, `h264_nvenc`, `scale_cuda`, uid 1000); NVENC itself is opened
  on the GPU machine.
- **Fixes from the re-review of step 10** (`application/viewersessions/viewersessions.go`,
  `internal/modules/profiles/application/sessions/sessions.go` reverted to its rule before #100,
  Seanime's cassette `disk.go` and `session.go`, `application/debridstream/browser_start.go`): the
  relayed lane counts as a slot of its own unless the very client that holds a viewer session
  took it for a browser's direct play (one profile on two devices takes two slots); the disk
  budget keeps no reference to ended sessions; a browser's start chooses first and takes the
  relayed lane only when it plays directly. Tests in `viewersessions/browser_slot_test.go`,
  `cassette/disk_test.go`, `debridstream/browser_start_test.go`.
- **Video is converted on the GPU only** (Seanime's cassette: new `encoder.go`,
  `encode_source.go`; `session.go`, `pipeline.go`, `source.go`, `quality.go`, `playlist.go`,
  `settings.go`, `cassette.go`; `.github/workflows/ci.yml`): a converted session encodes with
  NVENC (NVDEC and `scale_cuda` when the GPU can decode the source, CPU decoding for Hi10p) on
  fixed 4 s segments; libx264 only when `GARCESLAB_VIDEO_ENCODER=x264` (CI, development). Seanime's
  local files' transcoder fell back to libx264 without a hardware encoder; it now offers only the
  original copied as it is and refuses the lower qualities (its characterization golden changes
  accordingly). Step 12 of the plan. Tests in `cassette/encoder_test.go` (NVENC argument
  goldens), `encode_source_test.go`, `encoded_tiers_fixtures_test.go` (libx264, CI) and
  `encoded_tiers_nvenc_test.go` (`nvenc` tag, the GPU machine).
- **Lower qualities converted on the GPU, within the owner's limit and without overheating**
  (new `infrastructure/budget/`; `application/playbacksession/`, `application/debridstream/`,
  `infrastructure/playbacksessions/transcoder.go`, Seanime's transcoder repository
  (`repository.go`, `playback_cassette.go`), `webapi/mediastream.go` and
  `webapi/playback_sessions.go`, `models.MediastreamSettings` with a `playback` version 2
  migration, `database.go`, `module.go`, `playback_sessions.go`, `internal/host/legacy.go`,
  `mobile.go`): the conversion budget (self-check, owner's limit, shared heat guard, video
  memory per process), the step-down to the original with a notice or the 60 s queue, the plain
  errors, the conversion settings in Seanime's transcoding settings (validated on save; new
  columns, so an existing row keeps its values and gets the defaults) and the status route. Step
  12 of the plan. Tests in `budget/budget_test.go`, `budget/selfcheck_test.go`,
  `playbacksession/service_test.go`, `transcoder/conversion_settings_test.go`, the host's schema
  and route goldens, and `playbacksessions/fixtures_test.go` (a converted session, libx264).
- **The disk caps are checked again when an ffmpeg exits** (Seanime's cassette `pipeline.go`,
  `disk.go`): the segment an ffmpeg is at can't be removed while it runs, and the caps were only
  checked when a segment was listed, so when two sessions shared the budget and one ffmpeg was
  still at its last segment as the other finished, the total stayed over its cap for good. The
  reaper now checks the caps once the ffmpeg exits, so the last segment of a finished ffmpeg
  outside the protected window goes too when the session is over its cap (`TestSessionDiskCap`
  and `TestReusedSegmentsAreProtectedByTheirNewPipeline` had that segment staying; they now
  expect it to go, and the second checks reused segments inside the new pipeline's window). Test
  `TestCapsAreCheckedAgainWhenAnFfmpegExits` in `disk_test.go` (it fails without the fix;
  `TestSharedDiskBudget` hit this on CI).
- **A custom hardware profile can't encode on the CPU either** (Seanime's cassette `session.go`):
  the check for a CPU encoder was a list of software encoders, so a custom profile naming `h264`
  (libx264), libopenh264, mpeg4, libkvazaar or librav1e passed. It is now a list of hardware
  encoders (`*_nvenc`, `*_qsv`, `*_vaapi`, `*_videotoolbox`) plus `copy`; anything else, or no
  encoder named (ffmpeg's default is libx264), is refused unless `GARCESLAB_VIDEO_ENCODER=x264`.
  Tests `TestCPUEncodersAreRecognisedByAnAllowList` and the custom-profile cases of
  `TestLocalTranscoderNeverEncodesOnTheCPU` (both fail on the previous check).
- **The browser's quality menu** (step 13; Seanime's web player: `video-core/video-core.tsx`,
  `video-core-hls.ts`, `video-core-settings-menu.tsx`, `video-core-resolution-menu.tsx`,
  `video-core-audio-menu.tsx`, `native-player/native-player.tsx`, `native-player.atoms.ts`, the
  debrid start `entry/_containers/debrid-stream/_lib/handle-debrid-stream.ts`; new
  `native-player/client-profile.ts`, `client-profile-env.ts`, `playback-quality.ts`,
  `video-core/video-core-playback-quality.tsx`, `api/hooks/playback_sessions.hooks.ts`): debrid
  starts in a browser ask for the `browser` playback type with the browser's capability profile
  and its remembered quality; a playback session's HLS stream plays without the browser check,
  with Settings → Quality (Auto, Original, 1080p, 720p, 480p; "Auto (720p)") and Settings →
  Playback info, the step-down notices, the 30 s session check (keep-alive, and Auto moving to a
  converted tier when a slot frees), the position kept across a quality change (VideoCore restores
  the position when a playback's stream address changes), the HLS audio renditions in the audio
  menu, and the player's own HLS quality button hidden for a session. Tests in
  `client-profile.test.ts`, `playback-quality.test.ts`, `stream-playback-type.test.ts`,
  `server-error-messages.test.ts`.
- **Another audio track, or a codec the browser failed on, during direct play** (plan §9.3 and
  §8.5; the debrid start's `audioTrack` in `contracts/streams.go`, `webapi/debrid.go`,
  `application/debridstream/`, `playback_sessions.go`; Seanime's web player
  `video-core-audio-menu.tsx`, `native-player/native-player.tsx`, `native-player.atoms.ts`, the
  torrent and debrid starts; new `native-player/stream-restart.ts`): the player starts the same
  debrid episode again with the chosen track (repackaged by the server) or without the codec that
  failed (taken out of the stored capability profile; once per episode), at the same position.
  Tests `TestChooseAnotherAudioTrackRepackages`, `TestChooseRequestOfAStart`, the browser start
  test, `stream-restart.test.ts`.
- **Auto-select ranks releases for the device and never drops one for its codecs or subtitle
  language** (step 14; Seanime's auto-select `comparison.go`; the Garceslab track probe and
  subtitle-aware step `trackprobe/probe.go`, `cache.go`, `autoselect/track_select.go`, the
  releases contract `trackprobe.go`; new `releases/domain/device_rank.go`,
  `playback/application/debridstream/device_rank.go`): the probe also keeps the video track and
  the audio channels (cache v4); the start's device profile (the TV preset without one) runs the
  start's ladder on each probed file, and the candidates rank by plays-here (direct, repackaged)
  then subtitles (preferred drawn as it is, translatable text, other text, image for OCR, none),
  then the ones that need conversion; probing stops only at the first preferred language that
  plays here; "require language" and "require codec" rank instead of dropping. Tests in
  `releases/domain/device_rank_test.go`, `track_device_rank_test.go`, the trackprobe cache and
  probe tests, `debridstream/device_rank_test.go`, `autoselect_test.go`.
- **Image subtitles become text (OCR)** (step 15; new `domain/ocr.go`, `application/ocrtracks/`,
  `infrastructure/ocr/`, `infrastructure/sqlite/ocr_tracks.go`, `webapi/playback_ocr.go`,
  `playback_ocr.go`; the playback version 3 migration (`ocr_tracks`) in `database.go`; the debrid
  start (`start_stream.go`, `browser_start.go`, `started_release.go`, `stream_events.go`), the
  playback sessions (`playbacksession/service.go`, `webapi/playback_sessions.go`), `module.go`,
  `internal/events/events.go`; Seanime's web player `native-player.tsx`, `ws-events.ts`; CI's media
  job installs Tesseract): a start whose wanted subtitles are only images gets the image track
  recognised by Tesseract once per file (signs skipped, low-confidence lines dropped, one thread,
  heat wait at 90/85 °C), stored in seanime.db and the data folder, listed in sessions, served by
  the OCR routes and added to the browser player; the translation reads ready OCR tracks as text
  sources (`playback/contracts/ocr.go`, `subtranslate/infrastructure/ocrsource/`, its `module.go`,
  `internal/host/subtranslate.go`). Tests listed in
  `docs/features/image-subtitle-ocr.md`.
- **The video conversion settings in the web** (step 16; Seanime's
  `settings/_containers/mediastream-settings.tsx`, new `video-conversion-settings.ts` and its test,
  `api/hooks/playback_sessions.hooks.ts`): the Transcoding page gets a "Video conversion" section
  with the server's self-check, the slots in use, the temperatures, the limit and the four heat
  temperatures (saved with the mediastream settings; untouched defaults stay unset).
- **Auto plays the original when the connection carries it** (test-server run; new `auto` rung in
  `domain/decide.go`, `domain/reasons.go`; `playbacksession/service.go`,
  `webapi/playback_sessions.go`; Seanime's web player `native-player.tsx`, new
  `original-stall.ts`, `playback-quality.ts`): Auto used to convert every time; it now copies the
  original (no GPU) into a playback session when the browser's bandwidth hint is at least 1.5
  times the file's bitrate, or when either is unknown, and the player asks the server to convert
  (`PATCH {originalStalled: true}`) as soon as that original stalls. Tests in
  `domain/decide_test.go`, `playbacksession/service_test.go`, `original-stall.test.ts`,
  `playback-quality.test.ts`; see `docs/features/browser-playback.md`.
- **The converter's copy of the episode file stays small and on disk** (test-server run;
  `infrastructure/loopback/` new `cache.go`, `server.go`; `infrastructure/transcoder/playback_cassette.go`,
  `playback_sessions.go`): the loopback source used Seanime's `FileStream`, one file per session
  in the system's temporary folder (a RAM disk in the container) that grew to the whole episode
  (the GPU reads faster than the episode plays). It now keeps pieces in the transcode folder with
  caps of 512 MiB per session and 1.5 GiB for all, least recently read first; the
  `FileStream.CachedUntil` method this PR had added is gone again. Tests in
  `loopback/cache_test.go` (`-race -count=50`); see `docs/getting-started/video-conversion.md`.
- **The converter works only a little ahead of the viewer** (test-server run; Seanime's cassette
  `pipeline.go`, new `pacing.go`; `encoder.go`): a head converted its whole range (100 segments)
  as fast as ffmpeg could, 6 to 9.5 times playing speed, and a Hi10p source decoded on the CPU
  drove the CPU past 90 °C. A remote source's head (the playback sessions') now reads at 1.5
  times playing speed after a 30 s burst (`-readrate`, `-readrate_initial_burst`) and covers at
  most 180 s of video; a CPU decoder gets 2 threads. The local files' transcoder is unchanged.
  Tests in `pacing_test.go`, `encoder_test.go`; see `docs/getting-started/video-conversion.md`.
- **Image subtitles: a read cut short is a failure** (test-server run; `infrastructure/ocr/pgsread.go`,
  `application/ocrtracks/service.go`, `playback_ocr.go`): when the debrid CDN refused the
  connection partway the read ended early, the OCR took it for the track's end and stored an
  empty "ready" track, never tried again and handed to the translation. Now such a read, and a run
  that read nothing, fail on the retry schedule, an empty ready track is run again, and a track
  without lines isn't translated. Tests in `ocr/fixtures_test.go` (`TestReadTrackCutShortIsAnError`),
  `ocrtracks/service_test.go`, `playback_ocr_test.go`.
- **A quality menu during direct play, and direct play that stalls goes to Auto** (owner decisions
  2026-12-27; Seanime's web player `native-player.tsx`, `video-core-playback-quality.tsx`, new
  `direct-quality.ts`, `stall-video.ts`; `webapi/debrid.go`, `webapi/playback_sessions.go`,
  `playbacksession/service.go`): a debrid episode played directly in a browser gets the quality
  menu (another quality restarts it through the server at the same moment), and when it stalls it
  restarts on Auto, converted under the original's bitrate, unless Original was picked on this
  network. New `GET /api/v1/playback/network` and the start's `originalStalled`. Tests in
  `direct-quality.test.ts`, `stream-restart.test.ts`, `playbacksession/service_test.go`,
  `webapi/playback_network_test.go`.
- **The subtitle side channel reads at the converter's pace** (test-server run;
  `infrastructure/playbacksessions/paced_reader.go`, `subtitles.go`): it read the file from each
  seek to its end unpaced through the loopback source, which filled the source's cache to its cap
  within a minute of a paced conversion; it is now paced by media time: at most 60 s of video
  ahead of the player (the media time of a byte position from the file's Cues), without Cues 3
  times the average bitrate after a 120 s burst. Tests in `playbacksessions/paced_reader_test.go`.
- **The converter starts its next part only near the end of the current one** (test-server run;
  Seanime's cassette `pipeline.go` prefetch, `pacing.go`; the web player's `video-core-hls.ts`,
  `playback-quality.ts`): a paced session's next head starts when the requests come within 30 s of
  the end of the head serving them, at most one head ahead, instead of Seanime's growing
  look-ahead; hls.js buffers about a minute of a playback session instead of up to 60 MB. The
  subtitle side channel's allowed media time grows at twice the wall clock (players at up to 2x).
  Tests in `pacing_test.go` (`TestPacedPrefetchStartsTheNextHeadNearTheEndOnly`),
  `playback-quality.test.ts`, `paced_reader_test.go`.
- **A retry asked as a run ends is not lost** (review after the merge with main;
  `application/ocrtracks/service.go`): a run stored its result and only then stopped counting as
  running, so a request in between was told "working" and queued nothing. The result, its
  `Changed` call and the end of the run are one step under the service's lock now, and `Enqueue`
  reads the stored record under it. Test `TestARetryAskedAsTheRunEndsIsNotLost`; it was the cause
  of a rare `TestOCRFailureIsRetried` failure.
- **The OCR state tests don't depend on the disk's speed** (`playback_ocr_test.go`): their
  database has no fsync (synchronous OFF) and a wait is a 30 s limit for a hang;
  `TestOCRStartIsForgottenWhenItsTrackFails` once took more than its 5 s in a full parallel run.
- **Native HLS players without headers or cookies** (`playbacksession/service.go` `viewerOr`,
  `playback_sessions.go`, `webapi/playback_sessions.go`, `security/webapi/middleware.go` and
  `guards.go` `RequestPresentedClientID`, `profiles/webapi/public_routes.go`, `host/legacy.go`):
  the TV's native HLS player names no client, so the middleware gave it a new id and the token
  check failed (401). A request that names no client is now checked against the session's own
  viewer (the token is bound to it, the session and the paths); one that names a client must
  still be that viewer. The HLS paths need no profile and answer CORS for any origin without
  credentials. Tests `TestANativePlayerWithoutClientIsOpenedByTheToken`,
  `security/webapi/playback_links_test.go`, `TestIsPublicRoute`.
- **The audio track picked is the stream's default** (`cassette/copy_source.go` `PreferAudio`,
  `encode_source.go`): the master playlist marked the file's default audio `DEFAULT=YES`, so
  after picking another track (`PATCH {audioTrack}`: a new session with that track) players
  started on the file's default rendition and the pick had no effect. The session's chosen track
  is now the default and first rendition, on the copy and the converted paths. Test
  `chosen_audio_test.go`.
- **Final review of #376**:
  - A track the viewer picked (`AudioPlan.Chosen`, the request named it) is also the only
    rendition marked `AUTOSELECT=YES`; the web player's HLS audio pick
    (`video-core/hls-audio-pick.ts`) only considers marked renditions when there are any, so a
    Japanese-first preference no longer undoes picking English. Tests `chosen_audio_test.go`,
    `TestTheNamedAudioTrackIsChosen`, `hls-audio-pick.test.ts`.
  - Audio names and languages in the master playlist can't break it (`quotedString`: no double
    quote or line break). Test `TestAudioNamesAreQuotedSafely`.
  - A playlist or segment request that named no client gets no new identity cookie or headers
    (`security/webapi/middleware.go`). The session token is documented as a bearer token
    (`playtoken/signer.go`, `docs/features/browser-playback.md`).
  - The profiles middleware decides "public" from the matched route only, not the decoded URL
    path (`profiles/webapi/middleware.go`). Test `TestPublicRoutesFollowTheMatchedRoute`.
  - The web's "only AUTOSELECT-marked renditions" rule applies only to our own playback
    session playlists (`/api/v1/playback/hls/`), not to another server's (an online stream's).
