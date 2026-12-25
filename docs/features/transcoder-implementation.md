# Watching any stream in the browser and on the TV: the transcoder plan
<!-- summary: Implementation plan for issue #100: client capability profiles, the direct / remux / audio-only / full decision, HLS sessions from debrid streams, the browser player, the shared GPU and heat budget with subtitle translation, the image and the tests -->

> **Status: plan only, nothing implemented.** Implementation starts once the owner approves this
> plan and answers the [questions](#questions-for-the-owner-preguntas-para-el-dueño). Issue #100.
> Base: `main` at `7d853035e` (release 1.2.0). The design follows the adopted design (refactor
> plan §8.8, "★ 2.ª PRIORIDAD", 2026-12-12), §4.6 bis (the stream start's states) and §6.3
> (the transcoder is not parked).

## Contents

1. [What the person using the app gets](#1-what-the-person-using-the-app-gets)
2. [Where things are today](#2-where-things-are-today)
3. [The design, mapped onto the code](#3-the-design-mapped-onto-the-code)
4. [Reused versus new](#4-reused-versus-new)
5. [The API between the clients and the server](#5-the-api-between-the-clients-and-the-server)
6. [The browser player](#6-the-browser-player)
7. [The TV](#7-the-tv)
8. [One GPU, one heat budget: sharing with subtitle translation](#8-one-gpu-one-heat-budget-sharing-with-subtitle-translation)
9. [Infrastructure on the mini PC](#9-infrastructure-on-the-mini-pc)
10. [Security](#10-security)
11. [Tests](#11-tests)
12. [Steps (one commit each)](#12-steps-one-commit-each)
13. [Size](#13-size)
14. [Risks](#14-risks)
15. [Questions for the owner (preguntas para el dueño)](#questions-for-the-owner-preguntas-para-el-dueño)

---

## 1. What the person using the app gets

- **In the browser** (Chrome, Edge, Firefox, Safari; a PC or a phone, at home or away through
  the tailnet): press play on any torrent or debrid episode and it plays in the page, with
  nothing installed. Subtitles (text, ASS with their fonts and image subtitles) and the audio
  track can be changed in the player, and so can the quality (Auto, Original, 1080p, 720p,
  480p) for slow connections.
- **On the TV:** nothing changes for releases that already play. Releases the TV can't decode
  (Hi10p, multichannel FLAC, DTS, TrueHD) and image subtitles it can't draw (PGS) play through
  the server instead of failing.
- **When something still fails**, the player says what happened and what to try, in plain words
  ("The server is already converting 2 videos…", "The link to this episode expired, press play
  again"), instead of a silent failure or "External player link is not set".
- **The server works only when it has to:** a release the device can play as it is still plays
  directly; the GPU only runs when the video itself has to be converted.

## 2. Where things are today

### Server (`internal/modules/playback`)

| Piece | Where | What it does today | Gap for #100 |
|---|---|---|---|
| Transcoder (was `internal/mediastream`) | `infrastructure/transcoder` (package `mediastream`) behind the `Transcoder` port | Direct play and HLS transcoding of **local files**; one **current media container** for the whole server (`playback.go`, `currentMediaContainer`); routes `/api/v1/mediastream/*` | Only local paths; one stream for everybody; nothing calls it for debrid streams |
| `cassette` | `infrastructure/transcoder/cassette` | HLS sessions (keyed by **file path**), ffmpeg pipelines per quality and per audio track, on-demand segments at the seek position, a quality ladder with an "Original" tier that copies H.264 8-bit (`isTransmuxableVideo`), audio copy or AAC (`DecideAudioTranscode`), hardware profiles (nvidia, qsv, qsv-low-power, vaapi, videotoolbox, custom, CPU fallback), a `Governor` that caps ffmpeg processes (default `NumCPU*2`), a client tracker that kills idle pipelines | Keyframes come from `ffprobe -show_entries packet` over the **whole file** (`keyframe.go`): fine on a disk, a full download for a debrid link. The nvidia profile always decodes on the GPU, which can't decode 10-bit H.264. No subtitle burn-in. MPEG-TS segments only |
| Matroska parser | `infrastructure/matroska` (`mkvparser`) | Tracks, `CodecPrivate`, attachments, chapters, **Cues** (`GetMetadata` reads `IDCues`), subtitle events from a stream (`ExtractSubtitles`) | Profile and bit depth of the video are not read from `CodecPrivate` (`generateMimeCodec` only says `avc1`/`hvc1`) |
| Direct stream manager | `infrastructure/directstream` | Serves a debrid file to a client with Range (`/api/v1/directstream/stream?id=…` + HMAC), its fonts, its subtitle events over the websocket, with the file cache and the paced reads of #199/#238 | Only byte serving (the "relay" the TV falls back to) |
| Stream start | `application/debridstream`, `domain/startstream.go` | The state machine of §4.6 bis: `selecting → adding → downloading_in_debrid → choosing_file → waiting_link → ready`; playback types `none`, `noneAndAwait`, `default` (parked desktop players: fails), `externalPlayerLink`, `nativeplayer` | No "choosing the path" step, no client profile |
| Viewer sessions | `application/viewersessions` | Up to 3 viewers; a direct stream takes a viewer slot, a relayed one the lane | A transcoded stream is a new kind of relayed stream |
| Settings | `shared/settings.Store`, `models.MediastreamSettings` | Transcoding on/off, hwaccel, preset, ffmpeg paths (web tab "Transcoding / Direct Play") | No limit of simultaneous conversions, no heat guard |
| HMAC tokens | `internal/util/hmac_auth.go`, `security/webapi/server_auth_middleware.go` | `?token=` signed for a path, **prefix match** allowed | Enough for HLS segments under one session prefix |

### Web (`seanime-web/src/app/(main)`)

- **A browser can't play torrent or debrid streams at all.** `getPlaybackType`
  (`entry/_containers/debrid-stream/_lib/handle-debrid-stream.ts:51-72` and the torrent copy)
  returns `nativeplayer` only inside the Electron app; a browser always gets
  `externalPlayerLink`, and without a link set it shows "External player link is not set".
  "Default" was the desktop media player, parked in #143 (S-16c) and shown as "Coming soon"
  (#149: `settings/_components/playback-settings.tsx:345-379`, `DesktopPlayerComingSoon`).
- **The player itself already exists and works in a browser:** `VideoCore`
  (`_features/video-core/video-core.tsx`) with hls.js 1.6.16 (`video-core-hls.ts`, quality and
  audio switching), JASSUB for ASS with the file's fonts (`video-core-subtitles.ts`), a canvas
  renderer for PGS (`video-core-pgs-renderer.ts`), media-captions for SRT/VTT, audio track
  menus. `NativePlayer` (`_features/native-player/native-player.tsx`) feeds it from the
  websocket (`watch`, `subtitle-event`, `error`), but it is **mounted only in Electron**
  (`_features/layout/main-layout.tsx:69-77`).
- `codec-utils.ts` only calls `canPlayType` (with the Matroska-on-Chromium trick), only for the
  local-file page `/mediastream`; no MediaCapabilities, no talk with the server.
- `/mediastream` (local files, hls.js against `/api/v1/mediastream/transcode/*`) works but is
  unreachable in practice: the local library scanner is parked.

### Mini PC

- RTX 3050 Laptop (GA107, 4 GB, 35 W), i5-11400H (6 cores, 12 threads), Intel UHD (Tiger Lake)
  for the kiosk display. NVIDIA driver with open kernel modules, PRIME offload, RTD3 (the GPU
  sleeps when idle), CDI for Docker (`nixos/nvidia-gpu.nix` in homelab-config). The GPU is
  already enabled (2026-12-21) for subtitle translation.
- The server image is Alpine with Alpine's `ffmpeg`: **no NVENC**, and the GPU is **not passed**
  to the server container (checked 2026-12-06).
- Measured with translation (PR #368, Qwen3-4B on llama-swap): GPU at 99 % and the CPU at about
  95 °C within 3 minutes, mostly from CUDA's busy-wait; a blocking-sync shim fixes the CPU part.
  **Heat is a real limit on this laptop.**

### GPU facts that shape the design (public NVIDIA sources)

- **NVENC sessions:** NVIDIA's Video Codec SDK 13.1 application note says non-qualified GPUs
  (GeForce) are limited to **12 concurrent encode sessions per system**, and the support matrix
  lists 12 for the RTX 3050 Laptop (1 NVENC unit). Older drivers had 3, then 5, then 8. The
  session count is not what limits us: **one NVENC unit, CPU decoding of Hi10p and heat are.**
  The default limit is therefore set by heat, not by the session cap (section 8).
- **NVDEC on Ampere** decodes H.264 **8-bit only** (no High10), HEVC 8/10/12-bit and AV1 8/10-bit.
  NVENC on Ampere encodes H.264 8-bit and HEVC 8/10-bit; **no AV1 encode, no H.264 10-bit
  encode**. So Hi10p is decoded on the CPU (about 2–3 cores for 1080p in real time) and encoded
  with NVENC.
- **NVIDIA's user-space libraries are glibc libraries.** They can't be loaded from an Alpine
  (musl) image, so the server image moves to Debian (section 9).

## 3. The design, mapped onto the code

### 3.1 Overview

```
client ── start (+ capability profile, quality) ──► debridstream start (state machine)
                                                     … waiting_link → choosing_path → ready
                                                                        │
                       domain.DecidePath(source, profile, request, guard)┘
                                                                        │
          ┌──────────────── direct ──────────┬── remux / audio / full ──┴─────────┐
          ▼                                  ▼                                     ▼
 TV: debrid link as today        HLS session (cassette, per session id)   refused: plain-language
 web: /directstream/stream       ffmpeg reads a loopback source URL       error (busy, hot, expired)
      (MKV by Range, today's      served by the direct stream reader
      native player path)         (cache + backoff, no debrid URL in ffmpeg)
```

### 3.2 Source description (new, `playback/domain/source.go`)

A pure description of what the file holds, built from the MKV header the server already reads
(`mkvparser.GetMetadata`), never from ffprobe over the network:

- container (`mkv`, `mp4`, other);
- video: codec (`h264`, `hevc`, `av1`, `vp9`, other), **profile and bit depth** read from
  `CodecPrivate` (new pure parser `domain/codecprivate.go`: `avcC` byte 1 is `profile_idc`,
  110 = High 10, 122/244 = 4:2:2/4:4:4; `hvcC` gives `general_profile_idc` and
  `bitDepthLumaMinus8`), width, height, frame rate;
- audio tracks: codec (`aac`, `opus`, `flac`, `ac3`, `eac3`, `dts`, `truehd`, `mp3`, `vorbis`),
  channels, language, default;
- subtitle tracks: kind `text` (SRT/plain), `ass`, `image` (PGS, VobSub), language, forced;
- duration, and whether the file has **Cues** for the video track (needed to copy video, 3.6).

### 3.3 Client capability profiles (new, `playback/domain/clientprofile.go`)

Each client sends a profile with the start request (JSON in section 5.2). The server validates
and clamps it:

- **`lg-webos` preset (fixed, server-side table):** containers MKV and MP4; H.264 up to High
  8-bit; HEVC Main/Main10; audio AAC, AC-3, E-AC-3, Opus, MP3, FLAC up to 2 channels; no DTS, no
  TrueHD; subtitles text and ASS (shown as text), **no image subtitles**; HLS native. The TV
  sends `{"preset":"lg-webos"}` plus an optional `model` so a model table can later override a
  field. The server owns the preset so a TV update isn't needed to fix a wrong guess.
- **`browser` (declared):** the web detects it (section 6.2) and sends the full list. The server
  never trusts it to widen anything dangerous: unknown codecs are ignored, `maxHeight` is
  clamped to 2160, a missing field means "not supported".

### 3.4 The decision ladder (new, `playback/domain/decide.go`)

`DecidePath(source, profile, request, guard) (Decision, error)`: a **pure function**, table-tested,
no clock, no network. `request` holds the chosen audio track, the chosen subtitle track (or
none), the quality (`auto`, `original`, `1080p`, `720p`, `480p`) and, for `auto`, the measured
bandwidth. `guard` is what the GPU and heat budget allows right now (section 8): may a full
conversion start, the highest output height, the encoder to use.

It returns **the cheapest path that works**, in this order:

| Path | When | ffmpeg work | GPU |
|---|---|---|---|
| `direct` | container, video, chosen audio and chosen subtitles all playable as they are, and the quality is `original` (or `auto` with enough bandwidth) | none | no |
| `remux` | video, audio and subtitles playable, container not (MKV in Firefox/Safari, or a browser that needs HLS) | copy video and audio into HLS segments | no |
| `audio` | video and subtitles playable, chosen audio not (E-AC-3, DTS, TrueHD, FLAC 5.1 on the TV) | copy video, audio → AAC (stereo, or 5.1 at 384k when the client takes 6 channels) | no |
| `full` | video not playable (Hi10p, HEVC in a browser without HEVC, 4:4:4), a lower quality asked, **or** the chosen subtitles are image subtitles the client can't draw (then `burnSubtitle = true`) | decode (GPU or CPU, 3.5), scale, overlay image subtitles if burning, encode H.264 8-bit | yes (NVENC) unless the encoder is CPU or QSV |

Extra rules:

- `remux` and `audio` copy the video, so their segments must start on keyframes: they need the
  file's Cues (3.6). Without Cues they become `full` (reason "this file has no seek index").
- Text and ASS subtitles are **never burned** by default: the browser draws ASS with JASSUB and
  the TV draws text. A client that draws neither gets the server's existing ASS → text
  conversion (`/directstream/subs/convert-subs`), still as a separate track.
- When `guard` refuses a full conversion: the TV is offered `direct` anyway with a warning (it
  may still play) and the browser gets `TRANSCODE_BUSY` or `SERVER_TOO_HOT` (5.6). When `guard`
  caps the height (heat), `full` encodes at that height and the reason says so.
- `auto` quality: with a bandwidth hint lower than about 1.3 × the source bitrate, the ladder
  picks the highest tier that fits (forcing `full`); without a hint it starts at the source and
  lets hls.js switch between at most three offered tiers.
- Every decision carries **reasons in plain words** ("The video is H.264 10-bit; this browser
  plays only 8-bit", "The audio is E-AC-3; it is converted to AAC"). They are logged on one line
  with the path, the client preset and a short source summary (never a URL), and shown in the
  player's "Playback info".

### 3.5 Encoder plan (new, `playback/domain/encodeplan.go`, pure)

Turns a `full` decision into what ffmpeg must do, with a **GPU decoder table** for the 3050
(H.264 8-bit 4:2:0 yes; H.264 10-bit no; HEVC 8/10/12-bit yes; AV1 8/10-bit yes; VP9 yes):

- **GPU decode possible** (H.264 8-bit, HEVC, AV1): `-hwaccel cuda -hwaccel_output_format cuda`,
  `scale_cuda=W:H:format=nv12`, `h264_nvenc` (today's nvidia profile).
- **GPU decode impossible** (Hi10p, 4:2:2/4:4:4): CPU decode with a **thread cap**
  (`-threads N`, N from the heat guard, default 4 of 12), `scale=W:H,format=nv12` (10 → 8-bit),
  then `h264_nvenc` from system memory. This replaces today's "always `-hwaccel cuda`".
- **Burn-in of image subtitles:** CPU path `[0:v][0:s:N]overlay` before `format=nv12`; on the
  GPU path the video is downloaded for the overlay (`hwdownload`), which is simpler and safe at
  1080p; a CUDA overlay is a later optimisation, not part of this plan.
- **Encoder choice:** `auto` (NVENC when the image has it and the GPU answers, else QSV if the
  Intel device is passed, else libx264 `veryfast`), or forced by the owner in the settings.
  `DetectHwAccelFailure` stays: a failing NVENC falls back to the next encoder for the next
  segment range, and the reason is logged.
- The plan is turned into ffmpeg arguments in `infrastructure/transcoder`; tests compare the
  arguments with golden files.

### 3.6 The transcoder for remote sources (`playback/infrastructure/transcoder`)

`cassette` is reused, not rewritten. Changes:

1. **Sessions keyed by session id**, not by file path, and no single "current media container"
   on the new path: several people can watch different streams. The local-file routes
   (`/mediastream/*`) keep working through an adapter that opens one session per client.
2. **Source abstraction:** `Input{Kind: local | loopback, Path | URL, Duration, Keyframes}`.
   For a debrid stream, ffmpeg reads
   `http://127.0.0.1:43211/internal/playback/source/<sessionId>?k=<secret>`: a loopback-only
   route served by the **direct stream reader** (the same Range reader with its file cache, paced
   reads and 429/backoff handling the relay already uses). Reasons:
   - the debrid URL never appears in ffmpeg's command line, its logs or `ps` (the "debrid links
     are secrets" rule and the redactor of §4.6 bis);
   - the video pipeline and each audio pipeline are separate ffmpeg processes; reading through
     one cached reader means the file is downloaded from the debrid service **once**;
   - an expired link (403/410 from the CDN) is seen by Go code, which can say `SOURCE_EXPIRED`
     instead of an ffmpeg exit code.
   ffmpeg gets `-reconnect 1 -reconnect_on_network_error 1 -reconnect_delay_max 5`,
   `-protocol_whitelist http,tcp` and `-format_whitelist matroska,webm,mov,mp4,mpegts` on the
   input, so a crafted file can't make it open other protocols or files.
3. **Keyframes without reading the whole file:**
   - copy paths (`remux`, `audio`): keyframe times from the MKV **Cues** the parser already
     reads (one ranged read near the end of the file). mkvmerge writes a cue for every video
     keyframe by default. A file whose cues are too sparse (gaps over 10 s) is treated as having
     none, and the decision becomes `full`;
   - `full`: segment boundaries on a fixed 4 s grid with forced keyframes at each boundary
     (`ForcedIDR` already exists; `makeDummyKeyframes` already builds such a grid from the
     duration). No index of the source is needed at all;
   - local files keep today's ffprobe extraction.
4. **Pipelines from the decision:** video `copy` or encode with the encoder plan; audio `copy`
   or AAC. The master playlist lists only the tiers the decision offers (at most three) and the
   audio tracks.
5. **Subtitle side channel for HLS sessions:** the video ffmpeg of each head also writes the
   subtitle tracks (text, ASS and image, all copied, no work) to a Matroska pipe. The existing
   `mkvparser.ExtractSubtitles` reads that pipe and the server sends the same `subtitle-event`
   messages the native player already handles. No second download, and the web's JASSUB, PGS and
   media-captions code stays as it is. Events are deduplicated by `GetSubtitleEventKey` after a
   seek starts a new head.
6. **Session lifetime:** a session ends when its viewer session ends, on `DELETE`, or after
   60 s without segment requests (the client tracker already purges idle pipelines). Segments
   live under the transcode directory on the container's `/tmp` tmpfs, removed with the session;
   a size cap per session (default 2 GB) evicts segments far behind the playhead.

### 3.7 The use case and the start state machine

- `domain/startstream.go` gains the step **`choosing_path`** between `waiting_link` and `ready`
  (planned in §4.6 bis). Its reason is the decision's first reason.
- New use case `application/playbacksession` (ports in its `ports.go`):
  - `SourceProbe`: the MKV header and Cues of a link (adapter over `mkvparser` + the direct
    stream reader; the header is already read for the track probe of the auto-select);
  - `Transcoder`: the existing port, widened to `OpenSession(ctx, Input, EncodePlan) (Session,
    error)` and the segment getters by session id;
  - `GPUBudget`: section 8;
  - `Clock`, for the idle timeout tests.
- The new playback type **`browser`** (the browser's built-in player) behaves like
  `nativeplayer` for the start, then sends `watch` with either the direct stream URL (path
  `direct`) or the session's master playlist (`streamType: "hls"`). `nativeplayer` stays for the
  Electron build.
- Viewer sessions: an HLS session is a relayed stream. It takes a **viewer slot** (not the single
  relay lane), so three people can still watch at once; the full-conversion limit is separate
  and smaller.

### 3.8 Settings (owner only)

Stored as a normal setting of the `playback` module through `shared/settings.Store`, applied to
**new sessions without a restart** (running sessions keep theirs), on the administration side
(today the server settings in the web; after #101 the separate admin panel):

| Setting | Default | Notes |
|---|---|---|
| `browserPlayback` | on | the browser's built-in player for torrent and debrid streams |
| `maxFullTranscodes` | **1** (see the questions) | simultaneous `full` conversions; shown next to "the GPU allows up to 12 sessions; heat is the real limit on this laptop" |
| `maxHlsSessions` | 3 | remux + audio + full together (cheap ones use no GPU; capped by the viewer slots anyway) |
| `encoder` | `auto` | `auto`, `nvidia`, `qsv`, `cpu` (today's hwaccel field, kept) |
| `heatGuard` | on, thresholds of section 8 | |
| existing `MediastreamSettings` | unchanged | ffmpeg paths default to the image's jellyfin-ffmpeg |

## 4. Reused versus new

| Reused as it is | Reused with changes | New |
|---|---|---|
| hls.js player, quality and audio switching (`video-core-hls.ts`, `video-core-audio.ts`) | `cassette`: sessions by id, remote input, Cues keyframes, fixed grid for `full`, encoder plan, subtitle side channel | `domain/source.go`, `codecprivate.go`, `clientprofile.go`, `decide.go`, `encodeplan.go` |
| JASSUB, PGS canvas, media-captions renderers | `nvidiaProfile`: CPU decode for what NVDEC can't decode | `application/playbacksession` + HTTP routes `/api/v1/playback/sessions`, `/api/v1/playback/hls/*` |
| `NativePlayer` websocket protocol (`watch`, `subtitle-event`, `error`) | `NativePlayer`: mounted in the browser too | loopback source route `/internal/playback/source/*` |
| `mkvparser` (tracks, Cues, `ExtractSubtitles`) | `startstream.go`: `choosing_path` step | `GPUBudget` + heat guard (`internal/shared/gpubudget`) and its llama-swap adapter |
| direct stream reader (cache, backoff, Range) | `debridstream` start: playback type `browser`, the profile | browser capability detection (`_features/video-core/_lib/client-profile.ts`) |
| HMAC prefix tokens, server password middleware | settings page "Transcoding / Direct Play" → limits and guard | plain-language error mapping in the web player |
| `DecideAudioTranscode`, `BuildQualityLadder`, `DetectHwAccelFailure`, `ForcedIDR`, `makeDummyKeyframes` | auto-select: exclusions become preferences (§4.6 ter) | fixture generator script; image smoke test |

## 5. The API between the clients and the server

All routes are under the server password / HMAC token rules (section 10). Error bodies follow the
structured contract (`errorCode`, `retryable`, `details`) of
[File chooser errors](file-chooser-errors.md); no text names the debrid service.

### 5.1 Starting

`POST /api/v1/debrid/stream/start` (and the torrent-stream twin) gains two optional fields:

```json
{
  "playbackType": "browser",
  "clientProfile": { "...": "see 5.2" },
  "quality": "auto",
  "bandwidthKbps": 6000
}
```

Old clients send neither and behave exactly as today. When the link is ready the server runs
`choosing_path` and sends the `watch` event (browser) or, for the TV, a `playback-decision` event
with the decision and the URL to play (the debrid link for `direct`, the master playlist
otherwise).

### 5.2 Capability profile

```json
{
  "preset": "browser",
  "containers": ["mkv", "mp4", "hls-ts"],
  "video": [
    { "codec": "h264", "maxBitDepth": 8, "profiles": ["baseline", "main", "high"], "maxHeight": 2160 },
    { "codec": "hevc", "maxBitDepth": 10, "maxHeight": 2160 }
  ],
  "audio": [
    { "codec": "aac", "maxChannels": 6 },
    { "codec": "opus", "maxChannels": 2 },
    { "codec": "flac", "maxChannels": 2 }
  ],
  "subtitles": { "text": true, "ass": true, "image": true },
  "hls": "mse",
  "screenHeight": 1080
}
```

The TV sends `{"preset": "lg-webos", "model": "…"}`; the server fills the rest from its table.

### 5.3 The decision (in `watch`, `playback-decision` and `GET /sessions/{id}`)

```json
{
  "sessionId": "b9f1…(128-bit, random)",
  "path": "full",
  "burnSubtitle": false,
  "video": { "action": "encode", "codec": "h264", "height": 1080, "decodeOn": "cpu", "encoder": "nvenc" },
  "audio": { "action": "encode", "codec": "aac", "channels": 2 },
  "reasons": ["The video is H.264 10-bit; this browser plays only 8-bit"],
  "playUrl": "/api/v1/playback/hls/b9f1…/master.m3u8?token=…",
  "qualities": ["original", "720p", "480p"],
  "audioTracks": [{ "index": 0, "language": "jpn", "codec": "flac", "channels": 6, "default": true }],
  "subtitleTracks": [{ "index": 2, "language": "spa", "kind": "ass", "default": true }]
}
```

`decodeOn` and `encoder` are shown only in "Playback info"; clients must not depend on them.

### 5.4 HLS session routes

| Route | What |
|---|---|
| `GET /api/v1/playback/sessions/{id}` | the decision, the state, the reasons |
| `PATCH /api/v1/playback/sessions/{id}` | `{quality}`, `{audioTrack}`, `{subtitleTrack}`; answers the new decision. Choosing an image subtitle on the TV switches the path to `full` with burn-in (new `playUrl`); choosing a track the client draws keeps the path |
| `DELETE /api/v1/playback/sessions/{id}` | ends it (the player closed) |
| `GET /api/v1/playback/hls/{id}/master.m3u8` | the master playlist (tiers + audio renditions) |
| `GET /api/v1/playback/hls/{id}/{quality}/index.m3u8`, `…/{quality}/segment-{n}.ts` | video |
| `GET /api/v1/playback/hls/{id}/audio/{track}/index.m3u8`, `…/audio/{track}/segment-{n}.ts` | audio |
| `GET /api/v1/playback/hls/{id}/att/{name}` | fonts for JASSUB |
| `GET /api/v1/playback/transcode-status` (owner) | active sessions with path and reason, the guard's state, temperatures, encoder |
| `GET/PATCH /api/v1/playback/transcode-settings` (owner) | section 3.8 |

Segment names are parsed with a strict pattern (`^segment-\d{1,6}\.ts$`), qualities and track
numbers against the session's own lists: nothing from the path reaches the filesystem.

### 5.5 Quality switch

- `auto`: hls.js switches between the offered tiers; the server encodes only the tier being
  requested and the client tracker stops a tier nobody asks for, so a switch costs one encoder,
  not three.
- A manual choice sets `hls.currentLevel`; choosing `original` on a session whose original tier
  is a copy costs no GPU.
- A quality that changes the path (for example `original` → `720p` on a `remux` session) is a
  `PATCH`, which answers a new `playUrl`; the player reloads at the same position.

### 5.6 Errors in plain words

| `errorCode` | Status | Message shown (English UI) | Meaning (Spanish) |
|---|---|---|---|
| `TRANSCODE_BUSY` | 409 | "The server is already converting {n} videos. Try again when one ends, or pick a release your device can play as it is." | Límite de conversiones lleno |
| `SERVER_TOO_HOT` | 503 | "The server is too hot to convert another video right now. Try a lower quality or wait a few minutes." | El guardián de temperatura no deja empezar |
| `SOURCE_EXPIRED` | 410 | "The link to this episode expired. Press play again." | El enlace del debrid caducó |
| `SOURCE_UNREADABLE` | 502 | "The server couldn't read this episode's file. Try another release." | La fuente falla o está cortada |
| `NO_ENCODER` | 500 | "The server can't convert videos (no working encoder). Ask the server's owner." | ffmpeg sin codificador |
| `UNSUPPORTED_SOURCE` | 422 | "This file uses a format the server can't convert ({codec})." | Códec desconocido |
| `SESSION_ENDED` | 404 | "This playback ended. Press play again." | Sesión caducada o cerrada |
| `SLOTS_FULL` | 409 | today's `LANES_FULL` text | Las 3 plazas de espectador en uso |

The browser maps hls.js fatal errors and `MediaError` 3/4 to these too (a decode error on a
`direct` path asks the server for a new decision with the failing codec marked unsupported, once).

## 6. The browser player

### 6.1 Player

- **Mount `NativePlayer` outside Electron** (`main-layout.tsx`): it is the same `VideoCore` the
  desktop app uses. The playback type for streams becomes `browser` when the server's
  `browserPlayback` is on; "External player link" stays as a choice in the settings, and the
  parked "Desktop media player" stays parked.
- `direct` plays the MKV from `/api/v1/directstream/stream` as the native player does today
  (Chromium plays MKV with H.264/AAC/Opus/FLAC). Firefox and Safari don't play MKV, so their
  profile has no `mkv` and the server answers `remux`.
- HLS uses **hls.js** (already a dependency, 1.6.16, pinned); Safari and iOS use native HLS
  (already handled in `video-core-hls.ts`). No new player library.
- **jassub** is pinned exactly (today `^2.5.6`).

### 6.2 Capability detection (new `client-profile.ts`)

- `MediaCapabilities.decodingInfo({type: "media-source", …})` for H.264 High 8-bit, High 10
  (`avc1.6e0028`), HEVC Main10 (`hvc1.2.4.L120.90`), AV1, and for audio AAC, Opus, FLAC, AC-3,
  E-AC-3 with 2 and 6 channels; `canPlayType` as the fallback (and for `file` playback of MKV,
  with the Matroska-on-Chromium trick of `codec-utils.ts`). Only `supported && smooth` counts.
- `screen.height × devicePixelRatio` caps `maxHeight`; mobile phones send 1080 at most.
- The result is cached per browser for a day and re-detected after a browser update (user agent
  change).

### 6.3 Subtitles: draw in the browser, don't burn

- **ASS:** JASSUB in the browser, with the fonts from the session (`/att/`). Burning ASS would
  cost a full conversion of every release with ASS (nearly all anime fansubs), and the subtitle
  could no longer be changed or turned off. Burn-in is kept only for image subtitles on clients
  that can't draw them; the browser draws PGS with its canvas renderer, so in practice burn-in is
  for the TV.
- **Events** reach the player through the existing `subtitle-event` messages: from the direct
  stream reader on `direct` (as today) and from the subtitle side channel on HLS (3.6).
- **Translated subtitles** (PR #368) are offered as one more track in `subtitleTracks`, through
  `subtranslate`'s contract, on every path.

### 6.4 Track switching

- Audio: HLS audio renditions (`hls.audioTrack`) on HLS paths; `audioTracks[i].enabled` on
  `direct` (Chromium only; elsewhere the path is `remux`, so HLS). An audio track the client
  can't decode turns a `direct` or `remux` session into `audio` through `PATCH`.
- Subtitles: client-side switch; only an image subtitle on a client without image support needs
  a `PATCH` (new path).

### 6.5 Settings and messages

- "Video playback" → "Torrent & Debrid Streaming": a new first choice **"Play in the browser
  (recommended)"**, replacing the dead end; the "Coming soon" desktop player stays.
- "Playback info" in the player shows the path and its reasons ("Converted on the server: the
  video is 10-bit").
- The server settings get the limits and the heat guard (3.8), and a small live status
  (sessions, temperatures) from `transcode-status`.

## 7. The TV

The TV keeps direct play from the debrid link. In a **separate TV PR** after the server's
(the TV repo, one PR, tested with GA Test):

- send `{"preset":"lg-webos"}` with the start;
- with a `full`/`audio` decision (Hi10p, FLAC 5.1, DTS, TrueHD, or a PGS subtitle chosen), play
  the server's HLS URL (webOS plays HLS natively) instead of failing first;
- the relay fallback (`videoTrackProblem`, MediaError 3/4 after the header was read) asks for a
  new decision instead of a byte relay;
- update `streamFailureMessage` ("Garceslab Anime can't transcode torrent or debrid streams") in
  `src/lib/player/direct-stream-format.ts`;
- PGS on the TV: today `src/lib/player/mkv/mkv-demux.ts` skips image subtitles; choosing one now
  means burn-in.

## 8. One GPU, one heat budget: sharing with subtitle translation

### 8.1 What PR #368 does today

Subtitle translation (`internal/modules/subtranslate`) has one scheduler goroutine
(`application/worker.go`) that hands chunks to up to `Slots` parallel LLM requests (default 2,
1–4, matching llama-server `-np 2`). It has no pause, no throttle and no GPU lock; its only gate
is `online` (the health check of llama-swap). llama-swap runs Qwen3-4B Q4_K_M with
`-c 16384 -np 2`, q8_0 KV cache and `ttl: 300`; `Warm` loads the model when a stream starts
resolving. That is about 2.5 GB of weights plus about 1.2 GB of KV cache: **close to the whole
4 GB**, while an NVENC session with a CUDA context needs roughly 200–400 MB. Translation also
drives the GPU to 99 % and, without the blocking-sync shim, the CPU to about 95 °C.

### 8.2 The shared budget (new `internal/shared/gpubudget`)

One budget object, created by the host composition root and given to both modules (shared
kernel, no module imports the other):

- **Policy (pure, `gpubudget/policy.go`, table-tested):** inputs: active full conversions and
  their decode side (GPU or CPU), translation demand (urgent window or background), CPU package
  temperature, GPU temperature, free VRAM. Outputs: `translationSlots` (0–2), `allowFull`
  (bool + reason), `maxOutputHeight`, `cpuDecodeThreads`, `encoderPreset`. With hysteresis
  (a state changes back only 5 °C below its threshold and after 60 s).
- **Default rules** (owner can change thresholds):

  | Situation | Translation | New full conversion |
  |---|---|---|
  | No conversion | normal (`Slots`) | allowed |
  | 1 conversion | 1 slot | allowed up to `maxFullTranscodes` |
  | 2 conversions | paused | refused (`TRANSCODE_BUSY`) |
  | CPU ≥ 90 °C or GPU ≥ 83 °C for 20 s | paused | allowed at most 720p, 4 decode threads, faster NVENC preset |
  | CPU ≥ 95 °C or GPU ≥ 87 °C | paused | refused (`SERVER_TOO_HOT`); running ones drop to 720p at the next head |
  | Free VRAM < 600 MB when a conversion starts | llama-swap paused (model unloaded) until the conversion ends | allowed |

  **Watching beats translating in the background**; when translation is for the episode being
  watched right now, the question of which one wins is for the owner (questions).
- **Sensors adapter:** CPU from `/sys/class/hwmon` (`coretemp`, "Package id 0"; readable in the
  container); GPU from `nvidia-smi --query-gpu=temperature.gpu,utilization.gpu,memory.used,memory.total --format=csv,noheader`
  every 5 s **only while something uses the GPU** (no polling wakes the sleeping GPU).
  `CGO_ENABLED=0` stays (no NVML binding).
- **llama-swap adapter:** `POST /api/models/pause` and `/api/models/resume` (llama-swap's API:
  pause unloads the model and refuses requests until resumed). Pinned to a llama-swap version
  that has them.
- **Subtranslate change (small, in #368's code once merged):** `schedule()` in `worker.go` uses
  `min(settings.Slots, budget.TranslationSlots())` next to the `online` check, and a paused
  budget counts as "offline, not failed": chunks wait, nothing is marked failed, the urgent
  window resumes first.
- **The blocking-sync shim** of the translation container is a prerequisite for #100 on the
  mini PC: without it the CPU is already at 95 °C before any conversion.

### 8.3 Order with #368

#368 is first in the owner's order. This plan's budget step (step 11) goes after #368 is merged
and changes only `worker.go`'s slot count in `subtranslate`. If #100 starts before #368 is
merged, step 11 adds the budget with only the transcoder as a user and the subtranslate hook
lands in #368 itself.

## 9. Infrastructure on the mini PC

Nothing here is applied by this plan; the owner applies it at deploy time, test server first.

### 9.1 The server image (in this repo, step 16)

- **Runtime base: Debian trixie slim**, pinned by digest at implementation time
  (`debian:trixie-slim@sha256:…`). Reason: NVIDIA's driver libraries injected by CDI are glibc
  libraries and don't load in Alpine (musl).
- **ffmpeg: jellyfin-ffmpeg 8.1.3-2**, the Debian trixie package, downloaded from the GitHub
  release and checked by SHA-256:
  - `jellyfin-ffmpeg8_8.1.3-2-trixie_amd64.deb`, sha256
    `82bd7422530740af738891c54b548eadf9bb572ff875976eddbe231e6f02482b`;
  - the arm64 package of the same release for the arm64 image (no NVENC there; CPU/V4L2).
  It has NVENC/NVDEC/CUDA filters, QSV (oneVPL), VA-API, libass and libplacebo, and is
  maintained for exactly this use. Binaries in `/usr/lib/jellyfin-ffmpeg/`; the default ffmpeg
  and ffprobe paths point there.
- Still rootless (uid 1000), `read_only`, `cap_drop: ALL`, `no-new-privileges`.
- `ENV NVIDIA_DRIVER_CAPABILITIES=compute,video,utility` (video = NVENC/NVDEC, utility =
  `nvidia-smi`).
- **CI image smoke test:** `ffmpeg -hide_banner -encoders` contains `h264_nvenc`, `h264_qsv`,
  `libx264`; `-hwaccels` contains `cuda`; `-filters` contains `subtitles`, `overlay`,
  `scale_cuda`; a 1-second CPU encode of a fixture works. (CI has no GPU; NVENC itself is tested
  on the test server.)
- Size: about +120 MB over today's image (accepted in the questions).

### 9.2 Compose (homelab server compose, applied by the owner)

```yaml
services:
  seanime:
    devices:
      - nvidia.com/gpu=all          # CDI, already enabled on the host
      # - /dev/dri/renderD128       # optional: Intel QSV as second encoder (questions)
    environment:
      NVIDIA_DRIVER_CAPABILITIES: compute,video,utility
    tmpfs:
      - /tmp:size=8g,mode=1777      # unchanged; segments live here, capped per session
```

The `llm` service of #368: llama-swap image pinned by version (not `:cuda` floating), with the
blocking-sync shim, `ttl: 300` kept.

### 9.3 Host (NixOS)

No change: the driver, CDI (`hardware.nvidia-container-toolkit.enable`) and RTD3 are in place.
Check on the test server that `nvidia-smi` inside the server container shows the GPU, that RTD3
wakes it for NVENC (a few hundred ms on the first segment) and lets it sleep again after.

### 9.4 Network for watching away from home

Through **Tailscale on the host** (the owner's plan): no port opened on the router, traffic
encrypted by WireGuard. The server's upload speed limits direct play from outside (a 1080p BD
release is 8–15 Mbps); `auto` quality and 720p/480p are for that.

## 10. Security

**Now (owner only):**

- Reach the server only over the LAN or the tailnet; never a public port or the VPS tunnel.
- **A server password is required before using the browser player from outside** (strict mode
  stays as decided in #308: Tailscale is treated like the LAN).
- All new routes go through the server password middleware; HLS URLs carry an HMAC token
  signed for the session prefix `/api/v1/playback/hls/{id}/`, valid for the session's life (max
  12 h), so a leaked URL dies with the session.
- Session ids are 128-bit random; a session belongs to its viewer session and client id;
  another client's id answers `SESSION_ENDED`.
- The loopback source route accepts only `127.0.0.1`/`::1` **and** a per-session secret; it is
  not registered on the public router group.
- ffmpeg: input protocol and format whitelists (3.6); no user text in ffmpeg arguments (tracks
  and qualities are indexes checked against the session); the custom hwaccel JSON stays owner
  only and validated (`customPatterns`).
- Limits against exhaustion: sessions per client 1, `maxHlsSessions`, `maxFullTranscodes`, the
  idle timeout, the segment size cap, the heat guard.
- Logs and messages: the redactor of §4.6 bis for every URL; tests with a fake secret prove the
  debrid link never reaches ffmpeg's arguments, logs, events or answers; no client text names
  the debrid service.

**Before other people use it: #101 first.** The settings of section 3.8 and `transcode-status`
move to the admin panel; viewers get only the playback routes. Per-user limits come with the
accounts.

## 11. Tests

### 11.1 Fixtures (generated, never copyrighted)

`scripts/fixtures/make-transcode-fixtures.sh` generates small (6 s, 320×180 to 1280×720) files
with ffmpeg from `testsrc2` + `sine`, deterministic, into a git-ignored folder; tests that need
them skip with a message when ffmpeg is missing, and a CI job installs the same pinned
jellyfin-ffmpeg to run them.

| Fixture | How |
|---|---|
| H.264 8-bit + AAC (direct everywhere) | `libx264 -profile:v high -pix_fmt yuv420p`, `aac` |
| **Hi10p** (H.264 10-bit) + **FLAC 5.1** | `libx264 -profile:v high10 -pix_fmt yuv420p10le`, `flac -ac 6` |
| **HEVC 10-bit** + Opus | `libx265 -pix_fmt yuv420p10le`, `libopus` |
| **AC-3 5.1** and **E-AC-3** | `ac3 -ac 6`, `eac3` |
| DTS, TrueHD | `dca -strict -2`, `truehd -strict -2` (experimental encoders, enough for detection) |
| **ASS** with an attached font | a hand-written `.ass` with styles + the repo's Roboto (Apache-2.0) as attachment |
| **PGS** | a small Go test helper writes a minimal `.sup` (one PCS/WDS/PDS/ODS/END display set, a coloured box); ffmpeg copies it into the MKV (ffmpeg can't encode PGS) |
| VobSub | `dvdsub` encoder from a bitmap of the same box |
| No Cues | muxed to a pipe (`-f matroska pipe:1 > file`): the Matroska muxer can't write Cues to a non-seekable output |
| Sparse Cues | keyframes every 20 s (`-g 500` at 25 fps), so the cues are 20 s apart |
| Cut-off file | the H.264 fixture truncated at 60 % |

### 11.2 Layers

- **Domain (pure, most of the cases):** `codecprivate` (every profile byte), `source` (each
  fixture's header → description), `DecidePath` (a table of about 50 rows: each fixture × TV and
  browser profiles × quality × chosen tracks × guard states, checking the path, the burn flag
  and the reasons), `encodeplan` (Hi10p → CPU decode; HEVC 10 → GPU decode + `format=nv12`;
  PGS → overlay), the budget policy (thresholds, hysteresis, with a fake clock).
- **Infrastructure with real ffmpeg (CPU encoder):** each path on each fixture: ffprobe the
  produced segments (codec, `pix_fmt yuv420p`, AAC channels, a keyframe at each segment start,
  durations within 0.1 s, the subtitle side channel's events equal the source's); seeking to
  the middle produces the right first segment; Cues keyframes equal ffprobe's for mkvmerge-like
  files.
- **Loopback source:** `httptest` debrid server with Range, 429 + `Retry-After`, 403/410 →
  `SOURCE_EXPIRED`, a stall; one download for two concurrent ffmpeg readers.
- **Security:** a fake secret in the debrid URL never appears in ffmpeg's arguments, logs, events
  or HTTP answers; path traversal and unknown qualities/tracks answer 404; the loopback route
  refuses non-loopback and a wrong secret; HMAC token of another session refused.
- **Concurrency:** sessions map, limit and budget under `-race -count=20`; the third full
  conversion refused while two run; settings change applies to new sessions only.
- **HTTP:** golden answers of the new routes; old clients (no profile) get exactly today's
  answers (characterization goldens of the start stay green).
- **Web (vitest):** profile detection with mocked `canPlayType`/`mediaCapabilities`; hls.js and
  `MediaError` → error code → message; the playback-type choice.
- **On the test server, with the GPU (manual, listed in the PR):** NVENC smoke; Hi10p + FLAC 5.1
  in Chrome; seeking; two conversions at once and the third refused; 30 minutes of one
  conversion **with translation running**, logging `nvidia-smi` and CPU temperature every 5 s
  (the heat guard must keep the CPU under its threshold); an 8-bit H.264 + AAC release still
  direct on the TV (GA Test); a PGS release on the TV with burn-in.

## 12. Steps (one commit each)

Server and web in **one PR** (#100 is one piece), commits in this order; each commit builds and
passes its tests. The TV PR follows.

| # | Commit | Tests in the commit |
|---|---|---|
| 1 | `test(playback): generate sample videos for every format the server must handle` (fixture script, PGS helper, CI job with pinned ffmpeg) | the generator's own check (each file probes as expected) |
| 2 | `feat(web): play torrent and debrid streams in the browser when the device can play the file as it is` (mount `NativePlayer` in the browser, playback type `browser` on the server = today's native path, settings choice, plain-language errors for the direct case) | vitest: playback type choice, error messages; server: start with `browser` behaves like `nativeplayer` |
| 3 | `feat(playback): read the video's profile and bit depth and describe each file's tracks` (`codecprivate.go`, `source.go`) | table tests per profile byte and per fixture header |
| 4 | `feat(playback): choose per device whether to play directly, repackage, convert the audio or convert everything` (`clientprofile.go`, `decide.go`, TV preset) | the ~50-row decision table |
| 5 | `feat(playback): plan the conversion per file (GPU or CPU decoding, burned image subtitles)` (`encodeplan.go`, ffmpeg argument builder) | golden ffmpeg arguments |
| 6 | `refactor(transcoder): let several people convert different videos at once` (sessions by id, local-file adapter) | existing cassette tests + new multi-session tests, `-race -count=20` |
| 7 | `feat(transcoder): convert debrid streams through the server's own cached reader` (loopback source, whitelists, `SOURCE_EXPIRED`) | httptest source (Range, 429, 410, stall), secret-leak tests |
| 8 | `feat(transcoder): seek in debrid streams without downloading the whole file` (Cues keyframes, fixed grid for `full`) | Cues vs ffprobe equality, sparse/no-cues fallback |
| 9 | `feat(transcoder): repackage, audio-only and full conversion from the decision, with burned image subtitles` | real-ffmpeg tests per fixture and path |
| 10 | `feat(transcoder): subtitles keep working during server conversion` (side channel → `subtitle-event`) | events equal the source's, dedupe after a seek |
| 11 | `feat(playback): the server stops overheating by sharing the GPU between conversion and translation` (`shared/gpubudget`, sensors, llama-swap pause, subtranslate slot hook) | policy table with fake clock, adapters with fakes, `-race` |
| 12 | `feat(playback): owner settings for how many videos the server converts at once` (settings store, admin routes, applies without restart) | store tests, golden routes |
| 13 | `feat(playback): browsers get a converted stream when they can't play the file as it is` (use case `playbacksession`, `choosing_path` step, session routes, viewer slot, decision logs, error codes) | httptest routes, start goldens unchanged for old clients, limit and refusal tests |
| 14 | `feat(web): pick quality, audio and subtitles while the server converts the video` (HLS session in the player, capability detection, quality menu with Auto, `PATCH` on path changes, "Playback info" reasons, server settings page) | vitest: detection, menus, error mapping |
| 15 | `feat(autoselect): releases a device can't play directly are no longer skipped, only ranked lower` | releases domain table tests |
| 16 | `build(docker): server image with GPU video conversion` (Debian trixie slim, pinned jellyfin-ffmpeg, smoke test) | image smoke job |
| 17 | `docs(playback): how browser playback and server conversion work` (feature page, homelab compose notes, modifications entry, this plan marked done) | docs index and links checks |

**If the owner agrees (question 1), commits 1–2 can go out first as their own small PR:** with
no infrastructure change the owner can already watch, from the browser and away from home,
every release whose video is H.264 8-bit and whose audio is AAC, Opus or FLAC stereo (most web
releases and many BD ones), with ASS and PGS subtitles. Releases with Hi10p, HEVC (in browsers
without HEVC) or AC-3/E-AC-3/DTS/TrueHD audio need the rest.

**TV PR (after the server's):** profile, HLS for converted decisions, relay asks for conversion,
messages, PGS burn-in. About 3–4 commits.

## 13. Size

| Part | Commits | Estimate |
|---|---|---|
| Fixtures + browser direct play (1–2) | 2 | 1–1.5 days |
| Domain: source, profiles, decision, encoder plan (3–5) | 3 | 2 days |
| Transcoder: multi-session, remote source, keyframes, paths, subtitles (6–10) | 5 | 4–5 days |
| GPU budget, settings, use case and routes (11–13) | 3 | 2.5–3 days |
| Web HLS player, auto-select, image, docs (14–17) | 4 | 2.5–3 days |
| **Server + web PR** | **17** | **about 12–15 working days** |
| TV PR | 3–4 | 2–3 days + GA Test |
| Test-server checks with the GPU (thermal soak, NVENC, TV) | — | 1 day with the owner |

## 14. Risks

| Risk | Why | What covers it |
|---|---|---|
| **Heat** | the laptop already reaches ~95 °C with translation alone without the shim; Hi10p decoding loads 2–3 CPU cores on top of NVENC | the shim is a prerequisite; the heat guard (pause translation, cap 720p, cap decode threads, refuse new conversions); default `maxFullTranscodes` 1; a 30-minute soak test on the test server before production |
| **VRAM (4 GB)** | the translation model + KV cache take ~3.7 GB; a CUDA context + NVENC needs 200–400 MB | free-VRAM check before a conversion; llama-swap pause (unload) while converting; QSV or CPU encoding as the fallback; measure on the test server |
| **NVENC session limit** | consumer GPUs have a per-system cap | today's cap is 12 (SDK 13.1 / support matrix); our limit (1–2) is far below it; `nvidia-smi` checked at start-up; a refused session falls back to QSV/CPU and logs why |
| **10-bit H.264 decoding** | NVDEC (and Intel's decoder) can't decode Hi10p | decoded on the CPU by design with a thread cap; one Hi10p 1080p stream fits; 2 at once plus translation is what the guard refuses |
| Debrid CDN limits and expiring links | ffmpeg reading a URL directly handles neither 429 nor expiry | ffmpeg reads the loopback source served by the existing reader (backoff, cache), `SOURCE_EXPIRED` asks the player to start again |
| Files without useful Cues | copy paths need keyframe-aligned segments | they become `full` (costs GPU, still plays); logged with the reason |
| The cached reader with several concurrent readers at different offsets | video and audio pipelines read different places | tested in step 7; if the cache can't serve both, audio is muxed into the video pipeline for remote sources (one ffmpeg per head) |
| Browser detection lies (`canPlayType` "probably" but playback fails) | browsers differ | one automatic retry with a new decision marking the codec unsupported (5.6) |
| Overlap with #368 in `playback` and `subtranslate` | both PRs change the start and the events | #368 merges first; step 11's hook is one line in `worker.go`; rebase by merging `main` |
| Image switch Alpine → Debian | new base, bigger image | smoke test in CI, test server first, compose `image:` pinned so a rollback is one line |

---

## Questions for the owner (preguntas para el dueño)

Solo decisiones de verdad; lo demás ya está decidido en el plan.

1. **¿Quieres que salga antes una PR pequeña con los pasos 1 y 2** (reproducir en el navegador
   las releases que el navegador ya puede reproducir tal cual, sin tocar el mini PC), para ver
   anime desde fuera ya, y el resto de #100 en la PR grande? Tú dijiste que #100 va "de una sola
   pieza"; esto sería la única excepción. Si dices que no, todo va junto (~12–15 días).
2. **¿Cuántas conversiones completas a la vez por defecto: 1 o 2?** La GPU permite 12 sesiones,
   pero el límite real es el calor del portátil y que Hi10p se decodifica en la CPU.
   Recomiendo **1** (puedes subirlo en los ajustes cuando quieras).
3. **Cuando estás viendo un episodio que necesita conversión y a la vez se está traduciendo el
   subtítulo de ese mismo episodio, ¿qué gana?** (a) la conversión (la traducción va más lenta o
   se pausa si hace calor; recomendado), o (b) la traducción (la conversión baja a 720p o usa la
   CPU).
4. **Si la memoria de la GPU no alcanza para las dos cosas, ¿qué prefieres?** (a) pausar la
   traducción (se descarga el modelo) mientras dure la conversión; (b) traducir con menos
   contexto para que quepan las dos; (c) convertir con la gráfica Intel (QSV) mientras se
   traduce, pasando también la Intel al contenedor (la usa el kiosco, pero su parte de vídeo es
   independiente). Recomiendo (a), y (c) como respaldo si en el servidor de prueba va bien.
5. **¿Aceptas cambiar la imagen del servidor de Alpine a Debian** (unos 120 MB más) con el
   ffmpeg de Jellyfin fijado por versión y suma SHA-256? Sin esto la GPU no se puede usar desde
   el contenedor.
6. **Límites de temperatura del guardián:** propongo pausar la traducción y bajar a 720p con la
   CPU a 90 °C (o la GPU a 83 °C) y no empezar conversiones nuevas a 95 °C (GPU 87 °C).
   ¿Te parecen bien o prefieres otros?
7. **Desde fuera de casa, ¿la calidad por defecto es "Auto" o una fija** (por ejemplo 720p, que
   gasta menos datos móviles pero obliga a convertir siempre)? Recomiendo "Auto".
8. **Contraseña del servidor:** para usar el reproductor del navegador desde fuera (Tailscale),
   el plan exige que el servidor tenga contraseña. ¿De acuerdo, o prefieres que Tailscale cuente
   como casa también para esto (como hoy en el modo estricto)?

Sources for the GPU facts: [NVENC application note, Video Codec SDK 13.1](https://docs.nvidia.com/video-technologies/video-codec-sdk/13.1/nvenc-application-note/index.html),
[NVIDIA video encode and decode support matrix](https://developer.nvidia.com/video-encode-decode-support-matrix),
[jellyfin-ffmpeg v8.1.3-2 release](https://github.com/jellyfin/jellyfin-ffmpeg/releases/tag/v8.1.3-2),
[llama-swap API (pause, resume, unload)](https://github.com/mostlygeek/llama-swap#readme).
