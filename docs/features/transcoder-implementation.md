# Watching any stream in the browser and on the TV: the plan
<!-- summary: Implementation plan for issue #100, the whole design: device profiles, a direct / remux / audio / full decision ladder, lower qualities (1080p, 720p, 480p, Auto) converted on the GPU for slow connections, an owner-set limit of simultaneous conversions shared with translation, device-aware auto-select ranking, OCR of image subtitles into text; PR 1 and PR 2 (the server and the browser) are done, the TV (PR 3) is next -->

> **Status: PR 1 and PR 2 done (PR 2 waits for the owner's test-server run); PR 3 (the TV) is
> next.** How it works now, for the people using it and for the owner:
> [Watching in the browser](browser-playback.md) (paths, quality menu, Auto),
> [Image subtitles to text](image-subtitle-ocr.md),
> [Subtitle-aware auto-select](subtitle-autoselect.md) (device ranking),
> [Video conversion and subtitle recognition](../getting-started/video-conversion.md) (the GPU,
> the limit, heat, OCR). Where the build differs from this plan, the PR's "Decisions for the
> owner" list says so (and the pages' "Differences from the plan").
>
> Issue #100. Base: `main` at `015c47a20`. This is the plan for the
> **whole** of #100, the design the owner adopted on 2026-12-12 (refactor plan §8.8,
> "★ 2.ª PRIORIDAD", points 1–8), with the later owner decisions applied: no burned subtitles
> (image subtitles become text by OCR) and auto-select ranks instead of excluding (both
> 2026-12-25), and **full video conversion on the GPU in scope** (2026-12-25, section 17).
>
> | PR | What | State |
> |---|---|---|
> | PR 1 (#373) | Generated test videos; the browser plays torrent and debrid streams **as they are** ([Watching in the browser](browser-playback.md), [Generated test videos](../development/test-videos.md)) | **Done**, merged 2026-12-25 |
> | PR 2 (#376) | The server side of #100 in **one piece**: decision ladder, repackaging, audio conversion, video conversion and lower qualities on the GPU, the web's quality menu, auto-select ranking, OCR | **Done** (steps 3–16), waiting for the test-server run |
> | PR 3 | The TV, after PR 2 | Planned |
>
> **Blocked on #368:** the base `015c47a20` has no `subtranslate` module yet. Step 12 (the
> conversion budget reuses translation's thermometer) and step 15 (OCR feeds translation) need
> PR #368 merged first; steps 3–11 and 13–14 don't (step 13's menu only offers lower qualities once step 12 is in, so trying it on the test server also waits for #368).
>
> **Network names used in this plan:** **LAN** (the home network), **tailnet** (Tailscale, the
> owner's way in from outside) and **internet** (anything else, including a future VPS). For
> **access**, the tailnet counts as home, as today. For the **default quality**, the tailnet is
> away from home (section 4.2).

## Contents

1. [What the person using the app gets](#1-what-the-person-using-the-app-gets)
2. [Where things are today](#2-where-things-are-today)
3. [The design, mapped onto the code](#3-the-design-mapped-onto-the-code)
4. [Video conversion on the GPU and lower qualities](#4-video-conversion-on-the-gpu-and-lower-qualities)
5. [OCR of image subtitles](#5-ocr-of-image-subtitles)
6. [Device-aware auto-select](#6-device-aware-auto-select)
7. [Reused versus new](#7-reused-versus-new)
8. [The API between the clients and the server](#8-the-api-between-the-clients-and-the-server)
9. [The browser player](#9-the-browser-player)
10. [The TV](#10-the-tv)
11. [Infrastructure on the mini PC](#11-infrastructure-on-the-mini-pc)
12. [Security](#12-security)
13. [Tests](#13-tests)
14. [Steps (one commit each)](#14-steps-one-commit-each)
15. [Size](#15-size)
16. [Risks](#16-risks)
17. [Owner decisions and remaining questions](#17-owner-decisions-and-remaining-questions)

---

## 1. What the person using the app gets

- **Done (PR 1, #373):** in a browser (on the LAN, or away through the tailnet), press play on a
  torrent or debrid episode and it plays in the page whenever the browser can play the file as
  it is. When it can't, the page says why in plain words.
- **PR 2, first of all: watching away from home on a slow connection.** Away from home the
  owner's upload measured about **3.8 Mbps**, while a 1080p release needs about **8.8 Mbps**, so
  the browser stalls. The player gets a **quality menu: Original, 1080p, 720p, 480p and Auto**.
  The lower qualities are converted by the server on the GPU while you watch; "Auto" picks the
  quality from the measured speed of the connection and changes it when the speed changes.
  Over the tailnet or the internet the player starts on **Auto**; on the LAN on **Original**.
- **PR 2, then, everything else the server can fix:**
  - releases whose **container or audio** the device can't play are repackaged, or only their
    audio is converted, on the CPU: MKV in Firefox/Safari, E-AC-3/AC-3 in a browser, DTS, TrueHD
    or FLAC 5.1 on the TV;
  - releases whose **video** the device can't play are converted: **HEVC in a browser without
    HEVC**, **Hi10p on the TV**, and files without a seek index;
  - **auto-select picks what this device plays as it is**, then releases with text subtitles over
    image subtitles; it no longer throws away a good release because of its codecs or its
    subtitle language (subtitle translation, PR #368, covers English and French text subtitles);
  - **image subtitles (PGS) become text** once per file, in the background, on the mini PC: the
    TV can show them and the translation can translate them.
- **When the server is busy or hot,** the player says so in plain words and, when the device can
  play the original, plays it at the original quality instead of failing.
- **Not done, on purpose:** burning subtitles into the picture (dropped by the owner; image
  subtitles reach the TV as OCR text).

## 2. Where things are today

### Server (`internal/modules/playback`)

| Piece | Where | Today | Gap |
|---|---|---|---|
| Transcoder (was `internal/mediastream`) | `infrastructure/transcoder` behind the `Transcoder` port (`internal/player/ports.go`) | Direct play and HLS of **local files**; one **current media container** for the whole server (`playback.go`) | Only local paths, one stream at a time, unused for debrid |
| `cassette` | `infrastructure/transcoder/cassette` | HLS sessions keyed by **file path**, pipelines per quality and per audio track, segments on demand at the seek position, an "Original" tier that copies the video (`isTransmuxableVideo`), audio copy or AAC (`DecideAudioTranscode`), hardware profiles (vaapi, qsv, nvenc) with a CPU fallback, a `Governor` capping ffmpeg processes, idle-pipeline cleanup | Keyframes come from `ffprobe -show_entries packet` over the **whole file** (`keyframe.go`): a full download for a debrid link. The image's ffmpeg has no NVENC and the container has no GPU |
| Matroska parser | `infrastructure/matroska` (`mkvparser`), on top of the EBML reader `internal/matroska` (element ids such as `IDCues`) | Tracks, `CodecPrivate`, attachments, **Cues** (`GetMetadata` reads `IDCues`), subtitle events from a stream (`ExtractSubtitles`), PGS packets turned into images with `internal/pgs` | Video profile and bit depth not read from `CodecPrivate` |
| PGS decoder | `internal/pgs` | Decodes PCS/WDS/PDS/ODS into images for the player | No fuzz test, no caps on sizes; not used for OCR |
| Direct stream manager | `infrastructure/directstream` | Serves a debrid file with Range (`/api/v1/directstream/stream?id=…` + HMAC), fonts and subtitle events over the websocket, with the file cache and paced reads (#199/#238) | — (reused as is) |
| Stream start | `application/debridstream`, `domain/startstream.go` | The state machine of §4.6 bis; playback types `none`, `noneAndAwait`, `default` (parked), `externalPlayerLink`, `nativeplayer` (used by the browser since #373) | No client profile, no "choosing the path" step |
| Track probe | `application/debridstream/track_probe.go` + `releases` auto-select | Reads the MKV header of the top cached candidates for subtitle languages | Doesn't know the device, excludes instead of ranking |
| Viewer sessions | `application/viewersessions` | Up to 3 viewers; direct streams take a viewer slot | An HLS stream is a new relayed kind |

### Web (`seanime-web/src/app/(main)`), after PR 1

- **The browser plays streams as they are** (#373): "Play in the browser" is the default for
  streams; `NativePlayer` is mounted in the browser and plays the direct stream with `VideoCore`
  (hls.js 1.6.16, JASSUB for ASS with the file's fonts, a canvas renderer for PGS,
  media-captions for SRT/VTT). Before loading, a `MediaCapabilities`/`canPlayType` check gives a
  plain message when the browser can't play the release ([details](browser-playback.md)).
- **What's missing:** anything the browser can't play as it is, a lower quality for a slow
  connection, and choosing the audio track in Chrome/Firefox (they play one track of a file).

### Subtitle translation (PR #368, draft)

`internal/modules/subtranslate` translates text subtitles on the GPU (llama-swap, Qwen3-4B
IQ4_XS). It has a **thermal guard** (medians of the last 3 CPU and GPU readings 5 s apart; pauses
at CPU 82 °C or GPU 80 °C, resumes at 70/65), reading the CPU from the kernel and the GPU from a
file a sidecar writes with `nvidia-smi`. It matters here three ways: the GPU, its video memory
and the heat are shared with video conversion (section 4.4), OCR feeds it text (section 5), and
its thermometer is reused.

## 3. The design, mapped onto the code

### 3.1 Overview

```
client ── start (+ capability profile, + quality) ──► debridstream start (state machine)
                                         … waiting_link → choosing_path → ready
                                                            │
        domain.DecidePath(source, profile, request) ────────┘
                                                            │
  ┌───────── direct ────────┬──── remux / audio (CPU) ──────┼──── full (GPU) ───────────────┐
  ▼                         ▼                               ▼                               ▼
TV: debrid link (today)   HLS session (cassette, per       HLS session, encoded tiers      busy / hot / no GPU:
web: /directstream/stream session id): video copied,       (1080p/720p/480p), NVENC,       step down to the original
     (PR 1)               audio copy or AAC                fixed 4 s segments              when it plays, else a
                          └──── both read a loopback URL served by the cached direct stream reader ───┘  plain error
```

### 3.2 Source description (new, `playback/domain/source.go`)

Pure, built from the MKV header the server already reads (`mkvparser.GetMetadata`), never from
ffprobe over the network:

- container; video codec, **profile and bit depth** from `CodecPrivate` (new pure parser
  `domain/codecprivate.go`: `avcC` byte 1 is `profile_idc`, 110 = High 10; `hvcC` gives the
  profile and `bitDepthLumaMinus8`), width, height, frame rate, and the bitrate (file size ÷
  duration) used to say whether "Original" fits the connection;
- audio tracks: codec, channels, language, default;
- subtitle tracks: kind `text` (SRT), `ass`, `image` (PGS, VobSub), language, forced;
- duration, and whether the Cues index the video keyframes densely enough to copy the video
  (gaps of at most 10 s) and whether they index the subtitle track (used by OCR, section 5.3).

### 3.3 Client capability profiles (new, `playback/domain/clientprofile.go`)

Each client sends a profile (design point 1): containers; video codecs and profiles, including
10-bit; audio codecs and channels; which subtitles it draws (text, ASS, image); its largest
resolution; and, optionally, a bandwidth hint.

- **`lg-webos` preset, a table on the server:** MKV and MP4; H.264 up to High 8-bit; HEVC
  Main/Main10; AAC, AC-3, E-AC-3, Opus, MP3, FLAC up to 2 channels; no DTS, no TrueHD; text and
  ASS subtitles (shown as text), no image subtitles; up to 2160p; HLS native. The TV sends
  `{"preset":"lg-webos"}` and an optional `model`, so a wrong guess is fixed on the server
  without a TV update.
- **`browser`, declared:** detected by the web (section 9.1). The server ignores unknown codecs
  and treats a missing field as "not supported".

### 3.4 The decision ladder (new, `playback/domain/decide.go`)

`DecidePath(source, profile, request) (Decision, error)`: a **pure function**, table-tested.
`request` holds the chosen audio and subtitle tracks and the **chosen quality** (`original`,
`1080p`, `720p`, `480p` or `auto`). It returns **the cheapest path that works** (design point 2;
the GPU only works when it is really needed):

| Rung | When | ffmpeg work | Where |
|---|---|---|---|
| `direct` | quality `original`; container, video, chosen audio and chosen subtitles playable as they are | none | — |
| `remux` | quality `original`; video and audio playable, container not (MKV in Firefox/Safari) | copy video and audio into HLS segments | CPU, negligible |
| `audio` | quality `original`; video playable, chosen audio not (E-AC-3/AC-3 in a browser, DTS, TrueHD, FLAC 5.1 on the TV) | copy video, audio → AAC (stereo, or 5.1 at 384k when the client takes 6 channels) | CPU, a few % of one core |
| `full` | the video isn't playable (HEVC without HEVC support, Hi10p on the TV); **or** a lower quality or `auto` was chosen; **or** a copy path is needed and the file has no usable Cues | decode, scale, encode H.264 8-bit with NVENC; audio copy or AAC | GPU (NVENC; NVDEC when it can decode the source, section 4.3) |

- The ladder is an ordered list of rungs, each a small function
  `func(source, profile, request) (Decision, bool)`; `Video.Action` is `copy` or `encode`.
- `full` only runs when the conversion budget allows it (section 4.4). The decision is pure;
  the budget is checked by the use case, which can **step down** to the original (design
  point 4), or answer a plain error. **"The device can play the original"** means the ladder at
  quality `original` returns a path without conversion: `direct`, or `remux`/`audio` **only
  when the file has usable Cues**. A file without Cues has no copy path, so when `full` can't
  start there is nothing to step down to except `direct`.
- **Subtitles never change the path:** the browser draws text, ASS and PGS itself; the TV draws
  text and ASS, and gets image subtitles as **OCR text** (section 5). Burning subtitles is
  dropped (owner, 2026-12-25), so no rung burns them.
- `remux` and `audio` copy the video, so segments must start on keyframes: they need the Cues
  (3.5). Without usable Cues those cases move to `full` at the source's resolution.
- Every decision has **reasons in plain words** ("The audio is DTS; the server converts it to
  AAC", "720p chosen; the server converts the video"), logged on one line with the path, the
  quality, the client preset and a short source summary (never a URL), and shown in the player's
  "Playback info".

### 3.5 The transcoder for debrid streams (`playback/infrastructure/transcoder`)

`cassette` is reused, not rewritten (design point 3):

1. **Sessions keyed by session id**, not by file path, with no single "current media container"
   on the new path. The local-file routes keep working through an adapter.
2. **Loopback source:** ffmpeg reads
   `http://127.0.0.1:<port>/source/<sessionId>?k=<secret>` from a **separate listener bound to
   `127.0.0.1` only** (a random port chosen at start; a unix socket isn't used because ffmpeg's
   HTTP client can't open one), not the main server's router. It is served by the **direct
   stream reader** (its file cache, paced reads, 429/backoff). The listener checks the
   connection's `RemoteAddr` (never `X-Forwarded-For` or any header) and a per-session secret
   `k`. The debrid URL never reaches ffmpeg's command line or logs, and the redactor of §4.6
   bis also removes `k=` from ffmpeg's arguments when they are logged; the video and audio
   pipelines share one download; an expired link (403/410) is seen by Go code and answered as
   `SOURCE_EXPIRED`. ffmpeg input gets `-reconnect` flags, `-protocol_whitelist http,tcp` and
   `-format_whitelist matroska,webm,mov,mp4`.
3. **Keyframes from the MKV Cues** for the copy paths (one ranged read near the end of the file;
   mkvmerge writes a cue for every video keyframe by default) instead of ffprobe over the whole
   file. Encoded tiers don't need them (fixed 4 s segments, section 4.3). Local files keep
   today's extraction.
4. **Pipelines:** the copy paths have one tier (the original): video `copy`, audio `copy` or AAC
   (`DecideAudioTranscode`, today's code). The `full` rung uses cassette's per-quality pipelines
   with the encoder of section 4.3.
5. **Subtitle side channel:** the video ffmpeg also copies the subtitle tracks into a Matroska
   pipe; `mkvparser.ExtractSubtitles` reads it and the server sends the same `subtitle-event`
   messages the native player already handles (deduplicated with `GetSubtitleEventKey` after a
   seek).
6. **Lifetime:** a session ends with its viewer session, on `DELETE`, or after 60 s without
   requests; an encoded tier no one has asked for in 30 s is stopped and frees its conversion
   slot. An HLS session takes a **viewer slot** (at most 3, as today).
7. **Disk caps on the `/tmp` tmpfs (8 GB):** segments live there and are removed with the
   session, but the tmpfs is **shared with the direct stream reader's file cache** (about
   1.2 GB per episode), and a copy path holds about twice the episode (the cached file plus its
   segments). So segments get a **per-session cap (1.5 GB)** and a **global cap (4 GB)**, both
   evicting the **oldest segments first** (never the one being played or the next three); an
   evicted segment is simply made again if the viewer seeks back. The caps are checked before
   each segment is written and covered by tests. The loopback source's file cache (step 6) is
   not the direct stream reader's: since the test-server run it is pieces on disk in the
   transcode folder (`playback-sources/`) with caps of its own, 512 MiB per session and 1.5 GiB
   for all, the least recently read pieces first (a GPU conversion reads the file faster than it
   plays: a 1.4 GB episode was all cached in RAM in 5 minutes before).

### 3.6 The use case and the start

- `domain/startstream.go` gains **`choosing_path`** between `waiting_link` and `ready` (planned in
  §4.6 bis); its reason is the decision's first reason. While a conversion waits for a free slot
  the state's reason says so ("Waiting for the server to free a conversion slot").
- New use case `application/playbacksession` with ports `SourceProbe` (MKV header + Cues of a
  link), `Transcoder` (widened: open a session from an input and a decision), `ConversionBudget`
  (section 4.4), `Clock`.
- The playback type for the browser becomes **`browser`**: starts like today's `nativeplayer`
  path (PR 1), then sends `watch` with the direct stream URL (`direct`) or the session's master
  playlist (`streamType: "hls"`). `nativeplayer` stays for the Electron build.

## 4. Video conversion on the GPU and lower qualities

### 4.1 When the video is converted

- **The person picks a lower quality** (1080p, 720p, 480p) or **Auto** in the player (design
  point 5). Lower qualities always mean converting.
- **The device can't play the video:** HEVC in a browser without HEVC; Hi10p on the TV (TV: only
  by exception, design point 6; direct play from the debrid link stays the normal path).
- **A copy path is needed and the file has no usable seek index** (no Cues): converted at the
  source's resolution instead of refusing.

The output is always **H.264 8-bit (High)** in MPEG-TS HLS segments: every browser and the TV
play it.

### 4.2 Qualities and "Auto"

| Quality | Video | Audio | Fits |
|---|---|---|---|
| Original | the file as it is (`direct`), or copied (`remux`/`audio`) | as the ladder decides | the source's bitrate (≈ 8.8 Mbps for a typical 1080p release) |
| 1080p | NVENC, 6 Mbps (max 6.6) | AAC stereo 128 kbps, or copy when playable | ≈ 7 Mbps |
| 720p | NVENC, 3 Mbps (max 3.3) | same | ≈ 3.5 Mbps: the owner's 3.8 Mbps away-from-home upload |
| 480p | NVENC, 1.2 Mbps (max 1.4) | same | ≈ 1.6 Mbps: mobile data |
| Auto | the original copied (`remux`/`audio`) when the bandwidth hint is at least 1.5 times the source's bitrate, or unknown; else hls.js switches between the encoded tiers by the measured bandwidth | same | the connection |

- **Auto plays the original when the connection carries it** (owner decision, 2026-12-26: the GPU
  only when it's needed). The `auto` rung of the ladder, before `full`: Auto, the original hasn't
  stalled, the profile's bandwidth hint is at least 1.5 times the file's bitrate (or the hint or
  the bitrate is unknown: it can't be checked, so the original is tried) and the remux or audio
  rung applies to the original. The decision is `remux`/`audio` with quality `auto` ("Auto
  (Original)" in the menu), always a session (never direct play: the menu and the step-down need
  one). When the original stalls, the player sends `PATCH {quality: "auto", originalStalled:
  true}`; the session keeps the stall and Auto converts from then on, starting on the best tier
  under the original's bitrate (or under the hint, when lower).
- **Paced, not flat out** (test-server run, 2026-12-26): a playback session's ffmpeg (converted,
  repackaged or its audio) reads its input with `-readrate 1.5 -readrate_initial_burst 30` and a
  head covers at most 180 s of video (`cassette/pacing.go`), so the encoder stays about three
  minutes ahead of where the head started, and the next head starts when the player's requests
  come near the end (prefetch), with a burst of its own; a seek or a tier switch is a new head as
  before. A request more than 12 s of video ahead of the head that covers it (a skipped
  opening, a switch back to a tier whose head is behind) gets a new head with its own burst
  instead of waiting for the paced one; requests in order stay one segment behind the head and
  wait for it. The copy and audio heads are paced too: they are cheap to run, but pacing them is
  what bounds how far ahead the debrid file is downloaded and cached. Before, a head converted its 100 segments as fast as it could (NVENC 6 to 9.5× playing
  speed; a Hi10p source took ~3 cores and reached 91 °C within seconds). A CPU decoder (Hi10p,
  AV1 12-bit, H.264 of unknown depth) gets `-threads 2`. The local files' transcoder isn't paced. The next head of a paced session starts when the
  first segment not made yet is within 40 s of the player's requests, whether the head before it
  still runs or not (a paced head ends about 100 s after it starts), and never more than one head
  ahead (Seanime's prefetch, a look-ahead growing with the request rate, started the head
  after next whenever a head finished); and the browser's hls.js buffers about a minute of a
  playback session (`maxBufferLength` 30, `maxMaxBufferLength` 60) instead of up to 60 MB, more
  than five minutes of 480p (test-server run: the converter ran 5 to 9 minutes ahead). The subtitle side channel's reader is paced by media time
  (`playbacksessions/paced_reader.go`: at most 60 s of video ahead of where a player at up to 2x
  speed is, the
  media time of a byte position read from the file's Cues, so a stretch above the average bitrate
  isn't read late; without Cues, 3 times the average bitrate after a 120 s burst): unpaced, it read the whole episode through the loopback source and filled its
  cache to the 512 MiB cap within a minute of a paced conversion (test-server run). The OCR of an
  image track still reads at its own 6 MB/s through the same cache, within the caps.
- **At most three tiers per session,** never above the source's resolution (a 720p release
  offers 720p and 480p). "Auto" lists the encoded tiers (1080p, 720p, 480p) in its master
  playlist, all cut on the same 4 s boundaries, so hls.js switches cleanly; it starts on the
  tier the profile's bandwidth hint (or hls.js's first estimate) allows.
- **One conversion per session, two ffmpeg processes at most during a switch:** only the tier
  being fetched runs. When Auto (or the person) switches, hls.js can fetch from both tiers for a
  moment, so the new tier's ffmpeg starts at the current position while the old one finishes its
  last requested segment and stops. A session uses **one conversion slot** however many times it
  switches, but the **video-memory check (section 4.4) is made per ffmpeg process**: when there
  isn't room for the new process, the switch waits for the old one to stop (at most two
  segments, 8 s) before starting it.
- **Default quality:** **Original on the LAN; Auto over the tailnet and the internet** (the
  owner's need is the tailnet away from home at about 3.8 Mbps). Today the server only knows
  "trusted local" (LAN and tailnet together, `isTrustedLocalClient`), so step 10 adds a small
  **network classifier** (LAN / tailnet / internet, from the connection's address, with tests;
  section 12). The access rules don't change: the tailnet still counts as home for access. The
  browser remembers a manual choice.
- Choosing Original while away from home is allowed; the menu shows the source's bitrate next to
  it ("Original, about 9 Mbps") so the person knows why it may stall.

### 4.3 The ffmpeg pipelines

- **Segments:** fixed **4 s**, with forced keyframes on each boundary
  (`-force_key_frames expr:gte(t,n_forced*4)`, closed GOPs, `-forced-idr 1`), so no source index
  is needed and any segment can be made on its own after a seek (input `-ss` at the segment's
  start, as cassette already does for its encoded tiers).
- **Decoding, by what NVDEC can do on the RTX 3050 (Ampere):** H.264 **8-bit only**, HEVC
  8/10/12-bit, AV1 8/10-bit.
  - H.264 8-bit, HEVC, AV1: decoded on the GPU (`-hwaccel cuda -hwaccel_output_format cuda`),
    scaled with `scale_cuda=W:H` (to 8-bit `nv12` for a 10-bit HEVC source), encoded with
    `h264_nvenc -preset p4 -rc vbr -b:v … -maxrate … -bufsize …`. The frames never leave the GPU.
  - **Hi10p (H.264 10-bit): decoded on the CPU** (NVDEC can't), then `format=nv12`,
    `hwupload_cuda`, `scale_cuda`, `h264_nvenc`. It costs CPU (1–2 threads for 1080p at
    realtime, measured on the test server during the PR) as well as GPU.
- **Encoder interface:** `VideoEncoder` with two implementations, **`nvenc`** (the mini PC) and
  **`x264`** (libx264, for CI and development machines without an NVIDIA GPU, chosen by an
  environment variable, never on the mini PC; section 4.5). cassette's other hardware profiles
  (vaapi, qsv) stay untouched and unused.
- **Self-check:** at start, and when the conversion setting changes, the server runs a one-second
  NVENC test encode. The result is shown in the admin settings: "Video conversion: ready (NVIDIA
  GeForce RTX 3050 Laptop GPU, driver 595.71.05)" or "Video conversion unavailable: the GPU
  driver is older than this server's video converter needs". When it fails, `full` is off
  (section 4.4 says what the player shows).

### 4.4 The conversion budget, shared with translation

The GPU, its 4 GB of video memory and the machine's heat are shared with subtitle translation.
New port `ConversionBudget` (`playback/application`), with one implementation in
`playback/infrastructure/budget`; a conversion starts only when **all** of these allow it:

1. **Owner-set limit of simultaneous conversions** (design point 4): a normal `playback` module
   setting through `shared/settings` and its typed config, `maxSimultaneousConversions`, on the
   **admin** side of the settings (the side #101 keeps for the owner), never the viewers'. It
   applies to **new** conversions without restarting the server; running ones continue.
   - **Default 2,** from the measurements below: with the translation model loaded about 800 MiB
     of video memory is free and each conversion takes about 290 MiB.
   - Next to the field, the GPU's known limits as a guide: "This GPU's encoder allows up to 12
     conversions at once; with subtitle translation running its memory allows about 2." It can be
     raised anyway. `0` turns video conversion off.
   - **Source of the 12:** NVIDIA's *Video Encode and Decode GPU Support Matrix*
     (developer.nvidia.com/video-encode-and-decode-gpu-support-matrix-new) and the *NVENC
     Application Note* of the Video Codec SDK 13, which give a limit of 12 simultaneous encode
     sessions per system on GeForce GPUs (checked 2026-12). Step 12 **checks it on the real
     driver** (with the translation model unloaded, open encode sessions one by one until one
     fails, and log whether the session limit or the memory ran out first); the guide text uses
     the measured number.
2. **Video memory, checked per ffmpeg process:** at least 400 MiB free before **each** ffmpeg
   that uses the GPU starts, including the second process of a tier switch (section 4.2)
   (`nvidia-smi --query-gpu=memory.free`, possible once the server container has the GPU with
   the `utility` capability; 290 MiB measured + margin).
   The translation model is **never unloaded** for a conversion (it would stop the translation of
   the episode being watched); llama-swap already unloads it after 300 s without use, which frees
   memory for more conversions.
3. **Heat:** the CPU and GPU medians of the **same thermometer as translation**. The sensor
   reader and the median-with-hysteresis guard move from `subtranslate/infrastructure/thermal`
   and `subtranslate/domain/thermal.go` to `internal/shared/thermal`, read by one loop; each
   module keeps its own limits. Conversions: no new one at CPU **85 °C** or GPU **82 °C**,
   accepted again at 75/72 (settings with these defaults, validated like translation's).
   Translation pauses first (at 82/80), so the person watching keeps priority over background
   translation. Running conversions are never stopped mid-episode.

**When a conversion can't start** (design point 4: wait or step down, and tell the person):

| Situation | The device can play the original | It can't |
|---|---|---|
| All slots in use | plays **Original** with the notice "The server is converting other videos right now, so this plays at the original quality." | waits up to 60 s in a queue ("Waiting for the server to free a conversion slot (1 ahead)"), then `TRANSCODE_BUSY` |
| Too hot | plays **Original** with "The server is too hot to convert video right now, so this plays at the original quality." | `SERVER_TOO_HOT` |
| No GPU / self-check failed / limit 0 | plays **Original** with "This server can't make lower qualities right now." | `CONVERSION_UNAVAILABLE` |

On Auto, the player keeps checking (`GET` the session every 30 s) and moves to an encoded tier
when a slot frees.

### 4.5 No CPU conversion by default, and why

There is **no CPU fallback** for encoding on the mini PC. Converting 1080p to 720p with libx264
at realtime takes several of the 12 threads **per viewer**; the measurements below already show
the CPU at 64–71 °C (sensor spikes to 80/85) with translation and one GPU conversion, and the
mini PC reached about 95 °C in 3 minutes with all cores busy (#368, before the blocking-sync
shim). A CPU encode would hit translation's 82 °C pause and this plan's 85 °C limit within
minutes, so the server would stop translating and soon stop converting anyway. When the GPU
can't convert, the player plays the original or says why (table above). The only CPU work in
`full` is decoding Hi10p, which NVDEC can't do. libx264 is used **only** in CI and on
development machines (section 13).

### 4.6 Measured on the test server

Mini PC, RTX 3050 Laptop 4 GB, NVIDIA driver 595.71.05, 2026-12-25:

| Load | Translation | Conversion | CPU | GPU | Video memory |
|---|---|---|---|---|---|
| Translation alone (Qwen3-4B IQ4_XS + blocksync shim) | a full 24-min episode in ~5 min | — | 56–66 °C (sensor spikes to 76) | max 73 °C | 2976 MiB with the model loaded |
| Translation + one 1080p→720p conversion (ffmpeg 7.1.1, `-hwaccel cuda -hwaccel_output_format cuda`, `scale_cuda=1280:720`, `h264_nvenc -preset p4 -b:v 3M`, realtime `-re`) | still ~5 min | held **1.0× realtime** throughout | 64–71 °C (brief sensor spikes to 80/85) | max 74 °C | 3265 MiB (+~290 MiB per conversion) |
| Conversion without `-re` (synthetic 1080p source) | — | **14.8× realtime** | — | — | — |

So the encoder is not the limit; **video memory is**: about 2 conversions at once while the
translation model is loaded, more once llama-swap unloads it (ttl 300 s).

`TestNVENCSessionLimit` on the same machine (2026-12-26, translation model unloaded; 1080p→720p
sessions of a test pattern uploaded from the CPU, so no GPU decoding): about **140 MiB per
session**; **12 sessions** ran, the 13th failed with `OpenEncodeSessionEx failed: incompatible
client key (21)` while 2077 MiB were free: the GeForce driver's session cap, not the memory. The
test tells the two apart by the error and the free memory (`nvencFailureCause`).

**The ffmpeg build matters:** ffmpeg builds that require NVENC API 13.1 (driver 610 or newer)
**fail** on this driver ("Required: 13.1 Found: 13.0"); ffmpeg 7.1.1 works. The image's ffmpeg
must open `h264_nvenc` on driver 595 (section 11).

## 5. OCR of image subtitles

### 5.1 What and why

A Blu-ray release often has only PGS subtitles (*Yu Yu Hakusho* ep 1 was picked for "having
English subtitles" and showed none on the TV). The TV can't draw image subtitles, and the
translation needs text. Burning them into the picture is dropped (owner, 2026-12-25); instead OCR
turns a PGS track into a text track **once per file**, in the background, on the mini PC, with
nothing sent outside.

### 5.2 The engine: Tesseract 5

- **Tesseract 5** (Apache-2.0), run as the `tesseract` command, with the "eng", "fra" and "spa"
  language data, from Debian's packages (`tesseract-ocr` 5.5 and `tesseract-ocr-eng`, `-fra`,
  `-spa`) in the new Debian image (section 11).
- **Why:** it is free and fully local, runs on the CPU only (no GPU, no clash with translation or
  conversion), adds tens of MB rather than hundreds, and is what the established PGS-to-SRT tools
  use (Subtitle Edit, PgsToSrt, pgsrip). Subtitle bitmaps are clean, high-contrast lines of text,
  the case Tesseract handles best.
- **Rejected:** PaddleOCR and EasyOCR (Python with Paddle/PyTorch, hundreds of MB, slow on a CPU,
  they want a GPU); any cloud OCR (not local, would send the owner's media out).

### 5.3 How it runs

1. **Trigger:** a stream starts (or "prepare the next episode" picks a release, #368) whose
   chosen or preferred subtitle track is an image track and there is no text track in a
   preferred or translatable language; also on demand from the subtitle menu.
2. **Read the PGS packets** with the Matroska parser through the direct stream reader:
   - when the Cues index the subtitle track (recent mkvmerge versions write cues for subtitle
     tracks), only those blocks are read with ranged requests: a few MB per episode;
   - otherwise one background sequential read of the file (about the size of the episode),
     paced like the relay, starting **at the current playback position** so the lines the viewer
     needs come first, then the rest.
3. **Decode PGS** with the existing `internal/pgs` decoder, hardened for untrusted input
   (bounds checks on every length, caps on bitmap size and objects per display set, a fuzz test),
   giving each subtitle its start, end, position and an RGBA bitmap.
4. **Prepare each bitmap:** crop to the objects, flatten on the alpha and luma to black text on
   white, upscale ×2, threshold; identical bitmaps (same hash) are recognised once.
5. **Recognise** with `tesseract - - -l eng --psm 6 tsv` (language from the track; one process
   at a time, `OMP_THREAD_LIMIT=1`, `nice 10`, a 10 s timeout per image), which gives the text
   and a confidence per word.
6. **Write a text track** (SRT, plus the position: top or bottom) and keep it in the module's own
   storage: a row in a new `ocr_tracks` table in `playback`'s database (versioned migration, the
   module owns its data) and the SRT in the data folder, keyed by the file's identity (release
   hash + file index + track number), with a size cap and the same retention rules as the
   translation cache.

A 24-minute episode has about 300–400 subtitle events; at roughly 0.1–0.3 s each on one core the
whole track takes 1–2 minutes of one core, and the first lines are ready within seconds.

### 5.4 Who uses the result

- **TV and web:** an extra subtitle track named "English (OCR, automatic)", offered on every path
  (direct included), through the same delivery as the translated subtitles of #368.
- **Translation:** `playback/contracts` exposes the OCR track as a subtitle source;
  `subtranslate` treats it like any English or French text track, so a PGS-only release ends
  with Spanish subtitles too.

### 5.5 Quality limits, and what the plan does about them

- **Works well:** clean Blu-ray dialogue (white or yellow text with an outline, one or two lines,
  bottom of the screen): expect almost all lines right, with occasional errors on italics and
  punctuation.
- **Doesn't work:** signs and titles drawn over the picture, karaoke, decorated or curved fonts,
  Japanese text, very small text.
- **What the plan does:**
  - lines with a mean word confidence under 60 are dropped, not shown wrong;
  - events that look like signs (several objects in one display set, at the top of the screen,
    or with unusual colours) are skipped; they would be wrong anyway;
  - the track name says it is automatic, and the original PGS track stays available in the
    browser (which draws it);
  - the log records how many lines were kept, dropped and skipped, per file.
- Auto-select still **prefers a real text track** over an image track that needs OCR (section 6).

### 5.6 CPU and heat

OCR runs one image at a time on one thread at low priority, so it uses at most one of the 12
threads. It waits while the shared thermometer's CPU median (section 4.4) is at 90 °C or more,
resuming at 85 °C. OCR results feed translation, so OCR for the episode being watched runs before
background translation chunks of other episodes; no change to `subtranslate`'s scheduler is
needed.

## 6. Device-aware auto-select

The rules live in `releases/domain` (§4.6 ter). The track probe already reads the MKV header of
the top cached candidates; it now also gets the **requesting device's profile** and runs the same
`DecidePath` per candidate (with quality `original`). **Nothing is excluded for codecs or
subtitle language any more; the candidates are ranked** (design point 8, with the 2026-12-25
decision that language is never a reason to drop a release):

1. **Plays here cheaply:** `direct`, `remux` and `audio` count as **one tier** (no conversion
   slot, no GPU; the difference between them is negligible for the viewer).
2. **Subtitles,** within that tier (text over image, as the owner decided on 2026-12-25):
   - a track in the preferred language (Spanish) that this device draws as it is (for the TV,
     text or ASS);
   - a text track in a translatable language (English, French), which translation turns into
     Spanish;
   - other text tracks;
   - an image track (PGS) in a preferred or translatable language, which OCR turns into text;
   - no usable subtitles.
3. **Then the releases that need `full`** (a conversion slot: Hi10p on the TV, HEVC in a browser
   without HEVC, no seek index on a device that needs a copy path), ranked by the same subtitle
   order.
4. Within each group, today's order (cached, resolution, group, size); `direct` before
   `remux`/`audio` only as a last tie-break.

The audio/video exclusions of today (E-AC-3/DDP, DTS, TrueHD, Hi10p…) become these ranks. Old
clients without a profile are ranked with the TV preset, which is today's behaviour for the TV.

## 7. Reused versus new

| Reused as it is | Reused with changes | New |
|---|---|---|
| `VideoCore`, hls.js, JASSUB, PGS canvas, media-captions, audio menus | `NativePlayer`: HLS sessions, quality menu (playback type `browser`) | `domain/source.go`, `codecprivate.go`, `clientprofile.go`, `decide.go` |
| `NativePlayer` websocket protocol | `cassette`: sessions by id, loopback input, Cues keyframes, NVENC encoder with fixed 4 s segments | `application/playbacksession`, routes `/api/v1/playback/sessions`, `/api/v1/playback/hls/*` |
| `mkvparser` (tracks, Cues, `ExtractSubtitles`) | `startstream.go`: `choosing_path`, waiting for a slot | loopback source route |
| direct stream reader (cache, backoff, Range) | debrid start: playback type `browser`, the profile, the quality | conversion budget, NVENC self-check, `maxSimultaneousConversions` setting |
| server access checks | track probe + auto-select: ranking per device | OCR worker, `ocr_tracks` table; playback token signer (per-start secret, bound to session and client, section 12.2) |
| `DecideAudioTranscode`, PR 1's test videos | `internal/pgs`: caps and fuzzing; thermometer moved to `internal/shared/thermal` | browser capability profile |
| | Docker image: Debian + jellyfin-ffmpeg + Tesseract | admin settings: "Video conversion" |

## 8. The API between the clients and the server

All routes go through the server's access checks and HMAC rules (section 12). Errors follow the
structured contract (`errorCode`, `retryable`, `details`) of
[File chooser errors](file-chooser-errors.md); no text names the debrid service.

### 8.1 Starting

`POST /api/v1/debrid/stream/start` (and the torrent-stream twin) gains optional
`"playbackType": "browser"`, `"clientProfile": {…}` and `"quality"` (`original`, `1080p`,
`720p`, `480p`, `auto`; absent: the default of section 4.2). Old clients send none and behave
exactly as today. When the link is ready the server runs `choosing_path` and sends `watch`
(browser) or a `playback-decision` event (TV) with the decision.

### 8.2 Capability profile

```json
{
  "preset": "browser",
  "containers": ["mkv", "mp4", "hls-ts"],
  "video": [
    { "codec": "h264", "maxBitDepth": 8, "profiles": ["baseline", "main", "high"] },
    { "codec": "hevc", "maxBitDepth": 10 }
  ],
  "audio": [
    { "codec": "aac", "maxChannels": 6 },
    { "codec": "opus", "maxChannels": 2 },
    { "codec": "flac", "maxChannels": 2 }
  ],
  "subtitles": { "text": true, "ass": true, "image": true },
  "maxHeight": 1080,
  "bandwidthKbps": 3800,
  "hls": "mse"
}
```

The TV sends `{"preset": "lg-webos", "model": "…"}`.

### 8.3 The decision

```json
{
  "sessionId": "b9f1…",
  "path": "full",
  "quality": "auto",
  "qualities": ["original", "1080p", "720p", "480p", "auto"],
  "video": { "action": "encode", "codec": "h264", "tiers": ["1080p", "720p", "480p"] },
  "audio": { "action": "encode", "codec": "aac", "channels": 2 },
  "reasons": ["Auto quality chosen; the server converts the video", "The audio is DTS; the server converts it to AAC"],
  "notice": "",
  "sourceBitrateKbps": 8800,
  "playUrl": "/api/v1/playback/hls/b9f1…/master.m3u8?token=…",
  "audioTracks": [{ "index": 1, "language": "jpn", "codec": "dts", "channels": 6, "default": true }],
  "subtitleTracks": [
    { "index": 3, "language": "eng", "kind": "image" },
    { "id": "ocr-3", "language": "eng", "kind": "text", "automatic": true, "state": "working" }
  ]
}
```

`sessionId` and `playUrl` are absent on `direct`. `notice` carries the step-down messages of
section 4.4. An OCR track's `state` is `working`, `ready` or `failed`; the client is told when it
changes by a websocket event.

### 8.4 Routes

| Route | What |
|---|---|
| `GET /api/v1/playback/sessions/{id}` | the decision, the state, the reasons, the notice |
| `PATCH /api/v1/playback/sessions/{id}` | `{audioTrack}` or `{quality}`: a new decision for the same viewer session (new `playUrl` when the path changes) |
| `DELETE /api/v1/playback/sessions/{id}` | the player closed |
| `GET /api/v1/playback/hls/{id}/master.m3u8`, `…/video/{tier}/index.m3u8`, `…/video/{tier}/segment-{n}.ts`, `…/audio/{track}/index.m3u8`, `…/audio/{track}/segment-{n}.ts` | HLS |
| `GET /api/v1/playback/hls/{id}/att/{name}` | fonts for JASSUB |
| `GET /api/v1/playback/ocr/{trackId}.srt` | an OCR track (also offered on `direct`) |
| `POST /api/v1/playback/ocr` | `{sessionId, track}`: ask for OCR of a track of **this viewer's session** now (subtitle menu) |

Segment names match `^segment-\d{1,6}\.ts$`; tiers and track numbers are checked against the
session's own list. Nothing from the path reaches the filesystem.

**OCR requests and track ids:** `POST /api/v1/playback/ocr` only accepts a session that belongs to
the caller's viewer session and client, and a `track` that is an image track in that session's
own list. It is rate-limited (one running OCR per session, at most 5 requests a minute per
client; more answer `429` with `retryable`). An OCR track id such as `ocr-3` means "the OCR of
track 3 **of this session's file**": the server resolves it through the session to the stored
OCR track of that file (release hash + file index + track number, section 5.3), so an id from
another session or another file resolves to nothing (`404`). `GET …/ocr/{trackId}.srt` takes the
session's token, like the HLS routes.

### 8.5 Errors in plain words

| `errorCode` | Status | Message shown | Meaning (Spanish) |
|---|---|---|---|
| `TRANSCODE_BUSY` | 503 | "The server is already converting as many videos as it can. Try again in a few minutes, or pick another release." | Todas las conversiones en uso y el original no se puede reproducir aquí |
| `SERVER_TOO_HOT` | 503 | "The server is too hot to convert video right now. Try again in a few minutes, or pick another release." | El servidor está demasiado caliente para convertir |
| `CONVERSION_UNAVAILABLE` | 503 | "This server can't convert video right now, and this release's video ({reason}) can't play on this device. Pick another release." | Sin GPU / conversión apagada y el vídeo no se puede reproducir tal cual |
| `SOURCE_EXPIRED` | 410 | "The link to this episode expired. Press play again." | Caducó el enlace del debrid |
| `SOURCE_UNREADABLE` | 502 | "The server couldn't read this episode's file. Try another release." | La fuente falla |
| `SESSION_ENDED` | 404 | "This playback ended. Press play again." | Sesión cerrada |
| `LANES_FULL` | 409 | today's `LANES_FULL` text (kept as is: the TV and old clients already know it) | Las 3 plazas en uso |

The browser maps `MediaError` 3/4 on a `direct` path to one automatic retry with the failing codec
marked unsupported (a new decision), then to these messages.

## 9. The browser player

### 9.1 Capability detection

`client-profile.ts`: `MediaCapabilities.decodingInfo` (type `media-source`) for H.264 High
8-bit and High 10, HEVC Main10, AV1, and AAC, Opus, FLAC, AC-3, E-AC-3 with 2 and 6 channels;
`canPlayType` as the fallback and for MKV by URL (PR 1's check, `codec-utils.ts`). Only
`supported && smooth` counts. Cached per browser for a day. The bandwidth hint is hls.js's last
estimate for this server, if any.

### 9.2 Quality menu

- The player's settings menu gets **Quality: Auto, Original, 1080p, 720p, 480p** (only the tiers
  the session offers). Picking one sends `PATCH {quality}` and continues from the same position.
- On Auto, the menu shows the tier playing now ("Auto (720p)"), or "Auto (Original)" while Auto
  plays the original (section 4.2).
- Away from home the player starts on Auto (section 4.2); the browser remembers a manual choice.
- The notices of section 4.4 show as a short message over the player and stay in "Playback info".

### 9.3 Subtitles and tracks

- Drawn in the browser: ASS with JASSUB (fonts from `/att/`), PGS with the canvas renderer, text
  with media-captions. The OCR text track is offered too.
- Audio: HLS audio renditions on HLS sessions, so **every audio track can be chosen in Chrome and
  Firefox** too; on `direct`, a track the browser plays can't be switched there (PR 1's message),
  so choosing another track moves the session to `remux`/`audio` with a `PATCH`.

### 9.4 Remote use

For **access**, a tailnet device is treated like one on the LAN (#308, #352, kept by PR 1). The
server isn't reachable from the internet today and this PR doesn't open it (section 12). For
the **default quality**, the tailnet is away from home: Auto (section 4.2).

## 10. The TV

The TV keeps direct play from the debrid link and asks for conversion only by exception (design
point 6). A **separate TV PR** after the server's (one PR, tested with GA Test):

- send `{"preset":"lg-webos"}` with the start;
- with an `audio` or `full` decision (DTS, TrueHD, FLAC 5.1; Hi10p), play the server's HLS URL
  (webOS plays HLS natively) instead of failing first;
- the relay fallback (MediaError 3/4 after the header was read) asks for a new decision, which
  converts when the failure is about decoding or the format;
- show OCR text tracks like any text track (`src/lib/player/mkv/mkv-demux.ts` skips image
  subtitles today; the OCR track arrives as an external text track, like translated ones);
- show the step-down notices and the new errors in plain words (`streamFailureMessage`,
  `src/lib/player/direct-stream-format.ts`).

The TV gets no quality menu: it is at home on the LAN and plays the original.

## 11. Infrastructure on the mini PC

**The image changes base and the server container gets the GPU.**

- **Docker image** (step 11):
  - runtime stage from `alpine` to **`debian:trixie-slim`** (NVIDIA's user-space libraries are
    glibc libraries and don't load in Alpine); the Go binary is already static
    (`CGO_ENABLED=0`), the `seanime` user (uid/gid 1000) and the folders stay the same;
  - **jellyfin-ffmpeg** instead of Alpine's ffmpeg, pinned by version and sha256 in the
    Dockerfile. The plan's earlier candidate was 8.1.3-2
    (`jellyfin-ffmpeg8_8.1.3-2-trixie_amd64.deb`, sha256
    `82bd7422530740af738891c54b548eadf9bb572ff875976eddbe231e6f02482b`). **It must open
    `h264_nvenc` on NVENC API 13.0 / driver 595** (section 4.6); if it needs 13.1, the step pins a
    **jellyfin-ffmpeg 7.1.x** build instead (ffmpeg 7.1.1 was measured working). Updating the
    host driver to 610+ is the other way out, the owner's choice, not required by this plan.
    **Checked in step 11: 8.1.3-2 is pinned.** Its Debian packages are built against
    nv-codec-headers n12.0.16.1, so it asks for NVENC API 12.0 (driver 520.56.06 or newer),
    below the 13.0 driver 595 offers (evidence and the GPU-machine check:
    [jellyfin-ffmpeg](../development/dependencies.md#jellyfin-ffmpeg-the-images-ffmpeg));
  - Tesseract with `eng`, `fra`, `spa` from Debian (step 15);
  - **size:** Debian slim plus jellyfin-ffmpeg is larger than Alpine with its ffmpeg, about
    +150–250 MB; the step measures it and writes it in the PR (measured: 230 MB → 447 MB);
  - the **smoke test** (CI) checks ffmpeg has the Matroska demuxer, the HLS/MPEG-TS muxer, AAC,
    libx264, `h264_nvenc` and `scale_cuda` listed, and `tesseract --version`/`--list-langs`. It
    can't open NVENC without a GPU: that is the test-server check (section 13.3).
- **Compose (the homelab repository), server service:**
  - `devices: [nvidia.com/gpu=all]` (CDI, as the translation container already uses);
  - `NVIDIA_DRIVER_CAPABILITIES=compute,video,utility` (`video` for NVENC/NVDEC, `utility` for
    `nvidia-smi` memory and temperature readings);
  - the `/tmp` tmpfs (8 GB) holds the HLS segments: copy paths take about the episode's size per
    session, encoded tiers much less (720p: ~1.4 GB per hour); removed when the session ends.
  - The GPU temperature sidecar file keeps working; reading `nvidia-smi` from the server
    container directly is possible afterwards but not needed.
- **NixOS:** the NVIDIA container toolkit is already enabled for the translation container; no
  change expected (checked in the test-server step).
- **CPU use:** repackaging and AAC take a few % of one core per viewer; Hi10p decoding 1–2
  threads per Hi10p conversion; OCR one thread at low priority.
- **Prerequisites shared with #368:** the blocking-sync shim on the translation container (heat);
  #368 merged first (the shared thermometer moves out of `subtranslate`).
- **Remote access:** Tailscale on the host (the owner's plan). No internet or VPS access in this
  PR (section 12).

## 12. Security

### 12.1 Scope: LAN and tailnet only

**Internet and VPS access is not opened in this PR.** It comes later, with accounts and #101
(the admin panel apart from the viewers' web); accounts will be created by the admin only (no
sign-up), and each user can change their own password. Nothing in this PR may block or weaken
that later step; section 12.3 lists what it will need, so the code here is built for it.

### 12.2 Now (owner only, before #101)

- Reach the server only over the LAN or the tailnet; never a public port or the VPS tunnel.
- Browser playback uses the server's existing access checks (PR 1): the tailnet counts as home.
  The existing check would refuse an internet device without the server password, but no
  internet path exists today.
- New routes require authentication like the rest of the API (design point 7).
- **HLS and OCR tokens: a new signer, not the existing one as is.** Today
  `GetServerPasswordHMACAuth` (`internal/core/hmac_auth.go`) signs with the **public constant
  `seanime-default-secret`** when there is no server password, and its tokens last **24 h**; a
  token isn't tied to a viewer. So `playback` gets its own signer:
  - a **random secret made at each start** (like `ClientIdentitySecret`), never derived from
    the password or a constant; a restart invalidates every playback token, which is fine
    because sessions don't survive a restart either;
  - each token is bound to the **session id and the client id** of the viewer session that
    opened it, and to the session prefix of the URL; the server checks all three, so **another
    viewer's (or another session's) token is refused**;
  - valid for the session's life, at most **12 h**; a session that outlives it gets a new
    `playUrl` from `GET /api/v1/playback/sessions/{id}`.
- Session ids are 128-bit random and **belong to their viewer session** and client id.
- The loopback source is a **separate listener bound to `127.0.0.1`**, checks the connection's
  `RemoteAddr` (never `X-Forwarded-For` or other headers) and a per-session secret (section 3.5).
- ffmpeg: protocol and format whitelists; no user text in its arguments (the quality is one of a
  fixed list).
- The conversion limit and thresholds are admin settings; viewers can't change them.
- `POST /api/v1/playback/ocr` is bound to the viewer's session and rate-limited (section 8.4).
- The PGS decoder reads untrusted data: bounds checks on every length, a cap on bitmap size
  (1920×1080) and on objects per display set, a fuzz test. Tesseract only ever gets PNGs the
  server made, with a timeout.
- The redactor of §4.6 bis for every URL and for the `token=` and `k=` query values; tests with a
  fake secret prove the debrid link and the tokens never reach ffmpeg's logged arguments, logs,
  events or answers; no client text names the debrid service.

### 12.3 What a later internet or VPS access needs (not built here; must stay possible)

Today "home" is decided by the client's address (`isTrustedLocalClient`,
`internal/modules/security/webapi/local_security.go`): loopback, private ranges and the tailnet
(`isTailscaleIP`) together, using the leftmost `X-Forwarded-For` when the proxy is trusted. If a
VPS reached the home server **over Tailscale**, every internet request would arrive from a
`100.x` address and count as home. So, before any internet access:

- **The network classifier** added in step 10 (LAN / tailnet / internet, with tests) is the base:
  requests that come **through the VPS never inherit "tailnet = home"**; the VPS's own tailnet
  address is classified as a proxy, not as a home device.
- The VPS is a **trusted proxy that overwrites `X-Forwarded-For`** (never appends a client's own
  header), and the server only reads that header from the VPS's address.
- TODO (before the VPS): the request boundary reads the **leftmost** `X-Forwarded-For` value from
  a trusted proxy, which a client can set itself if a proxy appends; read the value the VPS wrote
  (the rightmost one, or a header only the VPS sets) instead.
- **Tokens in URLs** (`?token=`, `?k=`) are kept out of the VPS's and the server's access logs.
- **TLS on the VPS.**
- A **per-user conversion quota** (with accounts), on top of the global limit of section 4.4.
- #101 first, as the design requires before opening transcoding to others.

This PR's part: the classifier exists and is tested, the playback tokens are bound to session and
client, the redactor covers the token values, and nothing new treats "trusted local" as "LAN".

## 13. Tests

### 13.1 Fixtures

PR 1's generated test videos ([Generated test videos](../development/test-videos.md)): H.264,
Hi10p, HEVC 10-bit, AC-3, E-AC-3, DTS, TrueHD, FLAC 5.1, ASS, SRT, clean and sign-like PGS, no
Cues, sparse Cues, a cut-off file. Added in PR 2: an **AV1** clip and a 720p H.264 clip (tier cap).

### 13.2 Layers (CI)

- **Domain (pure):** `codecprivate` per profile byte; `source` per fixture header; `DecidePath`
  as a table (each fixture × TV and browser profiles × chosen tracks × qualities: path, tiers and
  reasons); tier list capped at the source's resolution and at three; auto-select ranking (table
  of candidates per device).
- **Conversion budget:** fake clock, fake thermometer, fake memory reader: the limit setting
  changed at runtime applies to the next conversion only; 400 MiB memory floor; heat hysteresis;
  step-down to Original versus queue then `TRANSCODE_BUSY`/`SERVER_TOO_HOT`/
  `CONVERSION_UNAVAILABLE`; one slot per session across tier switches; the memory floor checked per ffmpeg process (a
switch waits for the old process when memory is short); `-race -count=20`.
- **Transcoder with real ffmpeg, CPU encoder:** `remux` and `audio` on each fixture (video copied
  bit-exact, AAC channels, a keyframe at each segment start); `full` with the **`x264`** encoder:
  each tier's resolution and bitrate within bounds, a keyframe exactly every 4 s, segments of
  two tiers start at the same times, seeking to the middle, Hi10p and HEVC 10-bit become H.264
  8-bit; Cues keyframes equal ffprobe's.
- **Loopback source:** `httptest` debrid server with Range, 429 + `Retry-After`, 403/410 →
  `SOURCE_EXPIRED`, a stall; one download for two readers.
- **PGS and OCR:** the decoder against the fixtures' known bitmaps; fuzzing; OCR of the clean
  fixture recognises at least 95 % of the characters of the known sentences; the sign-like
  fixture is skipped or dropped, never shown wrong; the SRT timings equal the display sets'; the
  worker waits on a fake hot CPU and resumes; OCR runs once per file.
- **Security:** fake secret and tokens never in arguments/logs/events/answers (`token=` and `k=`
  redacted); path traversal, unknown tiers and tracks → 404; the loopback listener refuses a
  wrong secret and ignores `X-Forwarded-For`; another viewer's or another session's token
  refused; tokens signed without a server password are not signed with a constant (two server
  starts give different tokens); a token past 12 h refused; the LAN / tailnet / internet
  classifier as a table (private ranges, `100.64.0.0/10`, loopback, public addresses, forwarded
  headers from an untrusted peer ignored); OCR route bound to the session and rate-limited.
- **Disk caps:** per-session and global segment caps evict the oldest segments first, never the
  playing one or the next three.
- **HTTP:** golden answers of the new routes; old clients get exactly today's answers (the start's
  characterization goldens stay green).
- **Web (vitest):** profile detection with mocked `canPlayType`/`mediaCapabilities`; quality menu
  and default (home versus away); notices; `MediaError` → message.

### 13.3 NVENC: gated, and checked on the test server

CI has no GPU, so **real-NVENC tests can't run there**:

- CI runs every `full` test with the `x264` encoder and the budget tests with a fake encoder; the
  NVENC encoder's **arguments** are checked by golden tests (the exact ffmpeg command per source
  kind: H.264 8-bit, HEVC 10-bit, Hi10p).
- Real-NVENC tests live behind the `nvenc` build tag and `GARCESLAB_TEST_NVENC=1`, and skip with a
  message otherwise. They are run by hand on the test server and their output is pasted in the PR.
- **Manual test-server checklist (listed in the PR):** the image's ffmpeg opens `h264_nvenc` on
  driver 595 and the admin settings show "Video conversion: ready"; from a phone through the
  tailnet with the connection limited to ~3.8 Mbps, a 1080p release plays on Auto without
  stalling and settles on 720p; 480p on mobile data; an HEVC release in a browser without HEVC; a
  Hi10p release on the TV (GA Test) with the CPU use logged; two conversions plus translation at
  once (temperatures and video memory logged; a third gets the step-down notice); the limit
  changed in settings applies to the next conversion without a restart; a direct-play release in
  Chrome; Firefox (remux); a DTS release in Chrome and on the TV (audio); a PGS-only release: OCR
  track on the TV and translated to Spanish.

## 14. Steps (one commit each)

**PR 1 (#373): done.** Test videos and browser direct play.

**PR 2 (the server side of #100, one piece).** The order puts the owner's main need, watching
away from home at a lower quality, as early as possible: steps 3–13 already give the browser
every path and the quality menu. PGS hardening (step 8) comes before the subtitle side channel
that reads PGS from the stream, and video conversion lands in the same commit as its limit and
heat guard, so a conversion never runs unguarded.

| # | Commit | Tests |
|---|---|---|
| 3 | `feat(playback): read the video's profile and bit depth and describe each file's tracks` | tables per profile byte and per fixture |
| 4 | `feat(playback): choose per device and quality whether to play directly, repackage, convert the audio or convert the video` (profiles, TV preset, ladder with the `full` rung, quality tiers) | the decision table |
| 5 | `refactor(transcoder): let several people use the server's video converter at once` (sessions by id, local-file adapter) | existing cassette tests + multi-session, `-race -count=20` |
| 6 | `feat(transcoder): read debrid streams through the server's own cached reader` (loopback source, whitelists, `SOURCE_EXPIRED`) | httptest source, secret-leak tests |
| 7 | `feat(transcoder): repackage debrid streams and convert only their audio, seeking without downloading the whole file` (Cues keyframes, copy pipelines) | real-ffmpeg tests per fixture |
| 8 | `fix(playback): image subtitles from untrusted files can't crash or exhaust the server` (`internal/pgs` caps, fuzzing, reading PGS packets by Cues or in the background) | known bitmaps, fuzzing |
| 9 | `feat(transcoder): subtitles keep working while the server repackages or converts the video` (side channel) | events equal the source's, dedupe after a seek |
| 10 | `feat(playback): browsers get a repackaged stream when they can't play the file as it is` (use case, `choosing_path`, routes, playback tokens bound to session and client, LAN / tailnet / internet classifier, segment disk caps, viewer slot, decision logs, errors) | httptest routes, token and classifier tests, disk caps, start goldens unchanged for old clients |
| 11 | `build(docker): run the server on Debian with a video converter that can use the GPU` (Debian base, jellyfin-ffmpeg pinned after the NVENC 13.0 check, smoke test) | image smoke job; NVENC opened on the test server |
| 12 | `feat(transcoder): convert video to lower qualities on the GPU, within the owner's limit and without overheating` (encoder interface `nvenc`/`x264`, encoded tiers, fixed 4 s segments, NVDEC or CPU decoding, self-check; and in the same commit the budget: `maxSimultaneousConversions`, per-process memory floor, shared thermometer moved to `internal/shared/thermal`, queue, step-down, `TRANSCODE_BUSY`, `SERVER_TOO_HOT`, `CONVERSION_UNAVAILABLE`, admin settings, NVENC session limit checked on the real driver). **Needs #368 merged.** | x264 tier tests and budget tests in CI, NVENC argument goldens, settings applied without restart, `nvenc`-tagged tests on the test server |
| 13 | `feat(web): pick a lower quality or Auto to watch smoothly on a slow connection` (capability profile, HLS sessions, quality menu, audio tracks, notices, "Playback info") | vitest |
| 14 | `feat(autoselect): pick releases this device plays as they are, and never drop one for its codecs or subtitle language` | ranking tables per device |
| 15 | `feat(playback): image subtitles become text the TV can show and the translation can translate` (Tesseract worker and image packages, storage table, track delivery, rate-limited OCR route, contract for `subtranslate`, heat wait). **Needs #368 merged.** | OCR accuracy on the fixture, sign skipping, once per file, fake hot CPU, rate limit, track ids resolved per session |
| 16 | `docs(playback): how browser playback, qualities, video conversion and subtitle recognition work` (feature pages, admin setting, this plan marked done) | docs index and links checks |

The owner asked for #100 in one piece, so PR 2 is **not split**. The test server can run the
branch from step 13 on (which, through step 12, needs #368 merged), so the away-from-home path is tried before steps 14–16 are finished.

**PR 3 (TV, after PR 2):** profile, HLS for `audio` and `full` decisions, relay asks for a
decision, OCR tracks, notices and messages. About 3 commits.

## 15. Size

| Part | Commits | Estimate |
|---|---|---|
| PR 1: test videos + browser direct play | 2 | done |
| PR 2: domain (3–4) | 2 | 1.5–2 days |
| PR 2: transcoder copy paths, source, PGS hardening, subtitles, use case with tokens, classifier and disk caps (5–10) | 6 | 4–4.5 days |
| PR 2: image change, GPU conversion with its budget (11–12) | 2 | 3–3.5 days |
| PR 2: web quality menu (13) | 1 | 1.5–2 days |
| PR 2: auto-select (14) | 1 | 1 day |
| PR 2: OCR + docs (15–16) | 2 | 2 days |
| **PR 2 total** | **14** | **about 13–15 working days** |
| PR 3: TV | 3 | 2–2.5 days + GA Test |
| Test-server checks with the owner | — | 1 day (NVENC, heat, slow connection) |

## 16. Risks

| Risk | What covers it |
|---|---|
| The pinned jellyfin-ffmpeg needs NVENC API 13.1 (driver 610+) and fails on driver 595 ("Required: 13.1 Found: 13.0") | step 11 opens `h264_nvenc` on the real driver before pinning; fall back to a jellyfin-ffmpeg 7.1.x build (7.1.1 measured working); the startup self-check turns conversion off with a plain message instead of failing streams |
| Video memory contention with translation (~800 MiB free with the model loaded) | default limit 2; 400 MiB floor checked before each ffmpeg process (a tier switch waits for the old process when short); step-down or queue; the model is never unloaded mid-translation |
| Heat with several viewers converting while translating | shared thermometer; translation pauses first (82/80 °C), new conversions refused at 85/82 °C; no CPU encoding; Hi10p CPU decoding measured on the test server (if hot, a Hi10p conversion counts as two slots, a one-line change) |
| Debian image is larger (+150–250 MB) and changes the base | static Go binary, same user and paths; smoke test; size written in the PR |
| NVENC can't be tested in CI | x264 path and argument goldens in CI; `nvenc`-tagged tests and the manual checklist on the test server |
| Seeking a file without Cues on an encoded tier reads up to the position | through the cached reader (paced, shared); the player shows "Seeking takes longer for this file" |
| Files without usable Cues can't be copied | they go to `full` at the source's resolution (needs a slot) instead of failing |
| The cached reader serving several readers at different offsets (video, audio, OCR) | tested in step 6; if needed, the audio is muxed in the video pipeline for remote sources (one ffmpeg per head) |
| Auto switching tiers often costs restarts of the encoder | hls.js ABR with its default hysteresis; one tier running per session; tested on the test server |
| OCR quality on decorated subtitles | confidence threshold, sign skipping, the track marked automatic, a real text track always preferred |
| OCR without subtitle Cues needs one full background read per file | done once per file, paced, starting at the playback position; stored for good |
| Browser detection says "probably" and playback fails | one automatic retry with a new decision, then a plain message |
| A tier switch runs two ffmpeg processes for a moment | one slot per session, but the memory floor is checked per process; the switch waits for the old process when memory is short |
| The `/tmp` tmpfs (8 GB) shared by the reader's file cache and the segments fills up | per-session (1.5 GB) and global (4 GB) segment caps, oldest first; the loopback source's cache is on disk with its own caps (512 MiB per session, 1.5 GiB for all) |
| Playback tokens readable or reusable by another viewer (the existing signer uses a public constant without a password and lasts 24 h) | a new per-start random secret; tokens bound to session id and client id; 12 h at most |
| A later VPS over Tailscale would make every internet request look like the tailnet | not opened in this PR; the LAN / tailnet / internet classifier, a trusted proxy that overwrites `X-Forwarded-For`, tokens out of access logs, TLS and per-user quotas are required first (section 12.3) |
| Steps 12 and 15 can't start before #368 merges | the other steps don't depend on it; the order lets steps 3–11 and 13–14 go ahead |
| Overlap with #368 in `playback` and the thermometer move | #368 merges first; OCR feeds `subtranslate` through a contract; the thermometer moves to `internal/shared/thermal` with its tests |

## 17. Owner decisions and remaining questions

**Decided by the owner:**

- **2026-12-12:** the design of refactor plan §8.8 ("★ 2.ª PRIORIDAD", points 1–8) that this
  plan implements; #100 in **one piece, without phases**.
- **2026-12-25:** no burned subtitles; image subtitles become text by OCR (Tesseract).
- **2026-12-25:** auto-select ranks and never excludes; language is not a reason to drop a
  release.
- **2026-12-25:** direct play in the browser shipped first as its own PR (PR 1, #373, merged).
- **2026-12-25: full video conversion is in scope** (the full #100): away from home the owner's
  upload measured about 3.8 Mbps while a 1080p release needs about 8.8 Mbps, so browser playback
  stalls and lower qualities are needed. Everything else above stays.
- Browser playback uses the existing access rules: the tailnet counts as home (#308, #352, kept
  in PR 1); owner-only use is fine before #101.

**Defaults chosen in this plan (say so if you want another):**

- At most **2 simultaneous conversions** (from the measured video memory), changeable in the
  admin settings without a restart.
- New conversions refused at CPU 85 °C or GPU 82 °C (accepted again at 75/72); OCR waits at
  90 °C.
- No CPU encoding on the mini PC (heat, section 4.5).
- Qualities 1080p 6 Mbps, 720p 3 Mbps, 480p 1.2 Mbps; **Auto by default over the tailnet and
  the internet, Original on the LAN**; no quality menu on the TV.
- **Auto-select order:** first the releases that play here without conversion (`direct`,
  `remux` and `audio` as one group), ordered by subtitles (text over image, the preferred
  language the device draws first); then the releases that need conversion, by the same
  subtitle order (section 6).
- Segment disk caps 1.5 GB per session and 4 GB in total; at most 5 OCR requests a minute per
  client.
- OCR languages English, French and Spanish; OCR on by default when a release has only image
  subtitles in a useful language; the OCR of the next episode starts when "prepare the next
  episode" (#368) picks it.

**Remaining questions:** none.
