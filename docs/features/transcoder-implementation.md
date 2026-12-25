# Watching any stream in the browser and on the TV: the plan
<!-- summary: Implementation plan for issue #100, light version: browser direct play first, device profiles with a direct / remux / audio-only decision on the CPU, device-aware auto-select ranking, OCR of image subtitles into text; full video conversion kept as a later option -->

> **Status: plan only, nothing implemented.** Issue #100. Base: `main` at `7d853035e`
> (release 1.2.0). **Scope decided by the owner (2026-12-25): the "light" version**, built as the
> first stage of the full design (refactor plan §8.8, "★ 2.ª PRIORIDAD") so nothing is thrown
> away later. No GPU work, no burned subtitles. Full video conversion stays documented as a
> [later option](#10-later-option-full-video-conversion).

## Contents

1. [What the person using the app gets](#1-what-the-person-using-the-app-gets)
2. [Where things are today](#2-where-things-are-today)
3. [The design, mapped onto the code](#3-the-design-mapped-onto-the-code)
4. [OCR of image subtitles](#4-ocr-of-image-subtitles)
5. [Device-aware auto-select](#5-device-aware-auto-select)
6. [Reused versus new](#6-reused-versus-new)
7. [The API between the clients and the server](#7-the-api-between-the-clients-and-the-server)
8. [The browser player](#8-the-browser-player)
9. [The TV](#9-the-tv)
10. [Later option: full video conversion](#10-later-option-full-video-conversion)
11. [Infrastructure on the mini PC](#11-infrastructure-on-the-mini-pc)
12. [Security](#12-security)
13. [Tests](#13-tests)
14. [Steps (one commit each)](#14-steps-one-commit-each)
15. [Size](#15-size)
16. [Risks](#16-risks)
17. [Owner decisions and remaining questions](#17-owner-decisions-and-remaining-questions)

---

## 1. What the person using the app gets

- **First, soon (its own small PR):** in a browser (at home, or away through the tailnet), press
  play on a torrent or debrid episode and it plays in the page, with nothing installed, whenever
  the browser can play the file as it is (in Chrome and Edge: H.264 8-bit video with AAC, Opus or
  FLAC stereo audio, which covers most web releases and many Blu-ray ones). Subtitles (text, ASS
  with their fonts, PGS) and the audio track can be changed. When it can't play, the page says
  why in plain words instead of "External player link is not set".
- **Then:**
  - releases whose **container or audio** the device can't play are repackaged or have only
    their audio converted by the server, on the CPU: MKV in Firefox/Safari, E-AC-3/AC-3 in a
    browser, DTS, TrueHD or FLAC 5.1 on the TV;
  - **auto-select picks what this device plays as it is**, then releases with text subtitles over
    image subtitles; it no longer throws away a good release because of its subtitle language,
    since subtitle translation (PR #368) covers English and French text subtitles;
  - **image subtitles (PGS) become text** once per file, in the background, on the mini PC: the
    TV can show them and the translation can translate them.
- **Not in this scope:** converting the **video** itself (Hi10p on the TV, HEVC in a browser
  without HEVC, a lower quality for mobile data). A release that needs it is ranked last by
  auto-select and, if chosen by hand, the player says why it can't play here.

## 2. Where things are today

### Server (`internal/modules/playback`)

| Piece | Where | Today | Gap for this scope |
|---|---|---|---|
| Transcoder (was `internal/mediastream`) | `infrastructure/transcoder` behind the `Transcoder` port | Direct play and HLS of **local files**; one **current media container** for the whole server (`playback.go`) | Only local paths, one stream at a time, unused for debrid |
| `cassette` | `infrastructure/transcoder/cassette` | HLS sessions keyed by **file path**, pipelines per quality and per audio track, segments on demand at the seek position, an "Original" tier that copies the video (`isTransmuxableVideo`), audio copy or AAC (`DecideAudioTranscode`), a `Governor` capping ffmpeg processes, idle-pipeline cleanup | Keyframes come from `ffprobe -show_entries packet` over the **whole file** (`keyframe.go`): a full download for a debrid link |
| Matroska parser | `infrastructure/matroska` | Tracks, `CodecPrivate`, attachments, **Cues** (`GetMetadata` reads `IDCues`), subtitle events from a stream (`ExtractSubtitles`) | Video profile and bit depth not read from `CodecPrivate`; no PGS bitmap decoding |
| Direct stream manager | `infrastructure/directstream` | Serves a debrid file with Range (`/api/v1/directstream/stream?id=…` + HMAC), fonts and subtitle events over the websocket, with the file cache and paced reads (#199/#238) | — (reused as is) |
| Stream start | `application/debridstream`, `domain/startstream.go` | The state machine of §4.6 bis; playback types `none`, `noneAndAwait`, `default` (parked: fails), `externalPlayerLink`, `nativeplayer` | No client profile, no "choosing the path" step |
| Track probe | `application/debridstream/track_probe.go` + `releases` auto-select | Reads the MKV header of the top cached candidates for subtitle languages | Doesn't know the device, excludes instead of ranking |
| Viewer sessions | `application/viewersessions` | Up to 3 viewers; direct streams take a viewer slot | An HLS stream is a new relayed kind |

### Web (`seanime-web/src/app/(main)`)

- A browser **can't play torrent or debrid streams at all**: `getPlaybackType`
  (`entry/_containers/debrid-stream/_lib/handle-debrid-stream.ts:51-72` and the torrent copy)
  returns `nativeplayer` only inside the Electron app, otherwise `externalPlayerLink`. "Default"
  (the desktop player) is parked (#143) and shows "Coming soon" (#149,
  `settings/_components/playback-settings.tsx:345-379`).
- **The player already exists and works in a browser:** `VideoCore` with hls.js 1.6.16, JASSUB
  for ASS with the file's fonts, a canvas renderer for PGS, media-captions for SRT/VTT, audio
  and quality menus. `NativePlayer` feeds it from the websocket (`watch`, `subtitle-event`,
  `error`) but is **mounted only in Electron** (`_features/layout/main-layout.tsx:69-77`).
- `codec-utils.ts` only calls `canPlayType`, only for the local-file page.

### Subtitle translation (PR #368, draft)

`internal/modules/subtranslate` translates text subtitles on the GPU (llama-swap, Qwen3-4B). Its
scheduler has no pause or throttle hook. It matters here only because OCR feeds it text and uses
CPU (section 4.6).

## 3. The design, mapped onto the code

### 3.1 Overview

```
client ── start (+ capability profile) ──► debridstream start (state machine)
                                            … waiting_link → choosing_path → ready
                                                               │
              domain.DecidePath(source, profile, request) ─────┘
                                                               │
     ┌──────── direct ─────────┬──── remux / audio (CPU) ──────┴──── not playable here ────┐
     ▼                         ▼                                                          ▼
TV: debrid link (today)   HLS session (cassette, per session id),          plain-language reason
web: /directstream/stream ffmpeg copies the video, audio copy or AAC,      (a future "full" rung
     (today's native      reads a loopback URL served by the cached        plugs in here)
     player path)         direct stream reader
```

### 3.2 Source description (new, `playback/domain/source.go`)

Pure, built from the MKV header the server already reads (`mkvparser.GetMetadata`), never from
ffprobe over the network:

- container; video codec, **profile and bit depth** from `CodecPrivate` (new pure parser
  `domain/codecprivate.go`: `avcC` byte 1 is `profile_idc`, 110 = High 10; `hvcC` gives the
  profile and `bitDepthLumaMinus8`), width, height;
- audio tracks: codec, channels, language, default;
- subtitle tracks: kind `text` (SRT), `ass`, `image` (PGS, VobSub), language, forced;
- duration, and whether the Cues index the video keyframes densely enough to copy the video
  (gaps of at most 10 s) and whether they index the subtitle track (used by OCR, section 4.3).

### 3.3 Client capability profiles (new, `playback/domain/clientprofile.go`)

- **`lg-webos` preset, a table on the server:** MKV and MP4; H.264 up to High 8-bit; HEVC
  Main/Main10; AAC, AC-3, E-AC-3, Opus, MP3, FLAC up to 2 channels; no DTS, no TrueHD; text and
  ASS subtitles (shown as text), no image subtitles; HLS native. The TV sends
  `{"preset":"lg-webos"}` and an optional `model`, so a wrong guess is fixed on the server
  without a TV update.
- **`browser`, declared:** detected by the web (section 8.2). The server ignores unknown codecs
  and treats a missing field as "not supported".

### 3.4 The decision ladder (new, `playback/domain/decide.go`)

`DecidePath(source, profile, request) (Decision, error)`: a **pure function**, table-tested.
`request` holds the chosen audio and subtitle tracks. It returns the cheapest path that works:

| Rung | When | ffmpeg work | Where |
|---|---|---|---|
| `direct` | container, video, chosen audio and chosen subtitles playable as they are | none | — |
| `remux` | video and audio playable, container not (MKV in Firefox/Safari) | copy video and audio into HLS segments | CPU, negligible |
| `audio` | video playable, chosen audio not (E-AC-3/AC-3 in a browser, DTS, TrueHD, FLAC 5.1 on the TV) | copy video, audio → AAC (stereo, or 5.1 at 384k when the client takes 6 channels) | CPU, a few % of one core |
| *(reserved)* `full` | video not playable | **not in this scope**: returns `NotPlayable` with the reason | — |

- **Designed for the later rung:** the ladder is an ordered list of rungs, each a small function
  `func(source, profile, request) (Decision, bool)`. The later `full` rung (section 10) is one
  more function at the end; the types already have the fields it needs (`Video.Action` is
  `copy` today, `encode` later). Nothing above it changes.
- Subtitles never change the path: the browser draws text, ASS and PGS itself; the TV draws text
  and ASS, and gets image subtitles as **OCR text** (section 4). Burning subtitles into the video
  is dropped.
- `remux` and `audio` copy the video, so segments must start on keyframes: they need the Cues
  (3.5). Without usable Cues the result is `NotPlayable` with "this file has no seek index"
  (auto-select ranks such releases lower for devices that would need a copy path).
- Every decision has **reasons in plain words** ("The audio is DTS; the server converts it to
  AAC"), logged on one line with the path, the client preset and a short source summary (never a
  URL), and shown in the player's "Playback info".

### 3.5 The transcoder for debrid streams, CPU only (`playback/infrastructure/transcoder`)

`cassette` is reused, not rewritten:

1. **Sessions keyed by session id**, not by file path, with no single "current media container"
   on the new path. The local-file routes keep working through an adapter.
2. **Loopback source:** ffmpeg reads
   `http://127.0.0.1:43211/internal/playback/source/<sessionId>?k=<secret>`, served by the
   **direct stream reader** (its file cache, paced reads, 429/backoff). The debrid URL never
   reaches ffmpeg's command line or logs; the video and audio pipelines share one download; an
   expired link (403/410) is seen by Go code and answered as `SOURCE_EXPIRED`. ffmpeg input gets
   `-reconnect` flags, `-protocol_whitelist http,tcp` and
   `-format_whitelist matroska,webm,mov,mp4`.
3. **Keyframes from the MKV Cues** (one ranged read near the end of the file; mkvmerge writes a
   cue for every video keyframe by default) instead of ffprobe over the whole file. Local files
   keep today's extraction.
4. **Pipelines:** video always `copy`; audio `copy` or AAC (`DecideAudioTranscode`, today's
   code). One quality only (the original), so no quality ladder.
5. **Subtitle side channel:** the video ffmpeg also copies the subtitle tracks into a Matroska
   pipe; `mkvparser.ExtractSubtitles` reads it and the server sends the same `subtitle-event`
   messages the native player already handles (deduplicated with `GetSubtitleEventKey` after a
   seek).
6. **Lifetime:** a session ends with its viewer session, on `DELETE`, or after 60 s without
   requests. Segments live on the container's `/tmp` tmpfs and are removed with the session.
   An HLS session takes a **viewer slot** (at most 3, as today); no other limit is needed for
   copy work.

### 3.6 The use case and the start

- `domain/startstream.go` gains **`choosing_path`** between `waiting_link` and `ready` (planned in
  §4.6 bis); its reason is the decision's first reason.
- New use case `application/playbacksession` with ports `SourceProbe` (MKV header + Cues of a
  link), `Transcoder` (widened: open a session from an input and a decision), `Clock`.
- New playback type **`browser`**: starts like `nativeplayer`, then sends `watch` with the direct
  stream URL (`direct`) or the session's master playlist (`streamType: "hls"`). `nativeplayer`
  stays for the Electron build.

## 4. OCR of image subtitles

### 4.1 What and why

A Blu-ray release often has only PGS subtitles (*Yu Yu Hakusho* ep 1 was picked for "having
English subtitles" and showed none on the TV). The TV can't draw image subtitles, and the
translation needs text. OCR turns a PGS track into a text track **once per file**, in the
background, on the mini PC, with nothing sent outside.

### 4.2 The engine: Tesseract 5

- **Tesseract 5** (Apache-2.0), run as the `tesseract` command, with the "eng", "fra" and "spa"
  language data.
- **Why:** it is free and fully local, runs on the CPU only (no GPU, no clash with translation),
  is packaged in Alpine (`tesseract-ocr` 5.5.x and `tesseract-ocr-data-*` in the community
  repository) so the image stays Alpine, adds tens of MB rather than hundreds, and is what the
  established PGS-to-SRT tools use (Subtitle Edit, PgsToSrt, pgsrip). Subtitle bitmaps are clean,
  high-contrast lines of text, the case Tesseract handles best.
- **Rejected:** PaddleOCR and EasyOCR (Python with Paddle/PyTorch, hundreds of MB, slow on a CPU,
  they want a GPU); any cloud OCR (not local, would send the owner's media out).

### 4.3 How it runs

1. **Trigger:** a stream starts (or "prepare the next episode" picks a release, #368) whose
   chosen or preferred subtitle track is an image track and there is no text track in a
   preferred or translatable language; also on demand from the subtitle menu.
2. **Read the PGS packets** with the Matroska parser through the direct stream reader:
   - when the Cues index the subtitle track (recent mkvmerge versions write cues for subtitle
     tracks), only those blocks are read with ranged requests: a few MB per episode;
   - otherwise one background sequential read of the file (about the size of the episode),
     paced like the relay, starting **at the current playback position** so the lines the viewer
     needs come first, then the rest.
3. **Decode PGS** with a new pure Go decoder (`playback/infrastructure/pgs`: display sets, PCS,
   WDS, PDS palettes, ODS run-length bitmaps, bounds-checked, fuzz-tested), giving each subtitle
   its start, end, position and an RGBA bitmap.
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

### 4.4 Who uses the result

- **TV and web:** an extra subtitle track named "English (OCR, automatic)", offered on every path
  (direct included), through the same delivery as the translated subtitles of #368.
- **Translation:** `playback/contracts` exposes the OCR track as a subtitle source;
  `subtranslate` treats it like any English or French text track, so a PGS-only release ends
  with Spanish subtitles too.

### 4.5 Quality limits, and what the plan does about them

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
- Auto-select still **prefers a real text track** over an image track that needs OCR (section 5).

### 4.6 CPU and the translation (the only coordination left with #368)

OCR runs one image at a time on one thread at low priority, so it uses at most one of the 12
threads. Translation runs on the GPU, but heats the CPU through CUDA's busy-wait unless the
blocking-sync shim is in place (measured: ~95 °C in 3 minutes). The plan:

- the shim is a prerequisite on the mini PC (already the plan of #368);
- the OCR worker reads the CPU package temperature (`/sys/class/hwmon`, `coretemp`) and waits
  while it is at 90 °C or more, resuming at 85 °C;
- OCR results feed translation, so OCR for the episode being watched runs before background
  translation chunks of other episodes; no change to `subtranslate`'s scheduler is needed for this
  scope.

## 5. Device-aware auto-select

The rules live in `releases/domain` (§4.6 ter). The track probe already reads the MKV header of
the top cached candidates; it now also gets the **requesting device's profile** and runs the same
`DecidePath` per candidate. **Nothing is excluded for codecs or subtitle language any more; the
candidates are ranked**, in this order:

1. **Playable on this device:** `direct` > `remux` > `audio` > not playable (Hi10p on the TV, no
   seek index) last; still a candidate, used only when nothing else exists, with the reason shown.
2. **Subtitles:**
   - a text track (ASS/SRT) in the preferred language (Spanish);
   - a text track in a translatable language (English, French), which translation turns into
     Spanish;
   - other text tracks;
   - an image track (PGS) in a preferred or translatable language, which OCR turns into text;
   - no usable subtitles.
3. Then today's order (cached, resolution, group, size).

The audio/video exclusions of today (E-AC-3/DDP, DTS, TrueHD, Hi10p…) become these ranks. Old
clients without a profile are ranked with the TV preset, which is today's behaviour for the TV.

## 6. Reused versus new

| Reused as it is | Reused with changes | New |
|---|---|---|
| `VideoCore`, hls.js, JASSUB, PGS canvas, media-captions, audio menus | `NativePlayer`: mounted in the browser | `domain/source.go`, `codecprivate.go`, `clientprofile.go`, `decide.go` |
| `NativePlayer` websocket protocol | `cassette`: sessions by id, loopback input, Cues keyframes, copy-only pipelines | `application/playbacksession`, routes `/api/v1/playback/sessions`, `/api/v1/playback/hls/*` |
| `mkvparser` (tracks, Cues, `ExtractSubtitles`) | `startstream.go`: `choosing_path` | loopback source route |
| direct stream reader (cache, backoff, Range) | debrid start: playback type `browser`, the profile | PGS decoder, OCR worker, `ocr_tracks` table |
| HMAC prefix tokens, server password middleware | track probe + auto-select: ranking per device | browser capability detection |
| `DecideAudioTranscode` | settings page: "Play in the browser" | fixture generator |

## 7. The API between the clients and the server

All routes go through the server password / HMAC rules (section 12). Errors follow the structured
contract (`errorCode`, `retryable`, `details`) of [File chooser errors](file-chooser-errors.md); no
text names the debrid service.

### 7.1 Starting

`POST /api/v1/debrid/stream/start` (and the torrent-stream twin) gains optional
`"playbackType": "browser"` and `"clientProfile": {…}`. Old clients send neither and behave
exactly as today. When the link is ready the server runs `choosing_path` and sends `watch`
(browser) or a `playback-decision` event (TV) with the decision.

### 7.2 Capability profile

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
  "hls": "mse"
}
```

The TV sends `{"preset": "lg-webos", "model": "…"}`.

### 7.3 The decision

```json
{
  "sessionId": "b9f1…",
  "path": "audio",
  "video": { "action": "copy", "codec": "h264" },
  "audio": { "action": "encode", "codec": "aac", "channels": 2 },
  "reasons": ["The audio is DTS; the server converts it to AAC"],
  "playUrl": "/api/v1/playback/hls/b9f1…/master.m3u8?token=…",
  "audioTracks": [{ "index": 1, "language": "jpn", "codec": "dts", "channels": 6, "default": true }],
  "subtitleTracks": [
    { "index": 3, "language": "eng", "kind": "image" },
    { "id": "ocr-3", "language": "eng", "kind": "text", "automatic": true, "state": "working" }
  ]
}
```

`sessionId` and `playUrl` are absent on `direct`. An OCR track's `state` is `working`, `ready` or
`failed`; the client is told when it changes by a websocket event.

### 7.4 Routes

| Route | What |
|---|---|
| `GET /api/v1/playback/sessions/{id}` | the decision, the state, the reasons |
| `PATCH /api/v1/playback/sessions/{id}` | `{audioTrack}`: an audio track the client can't decode moves the session to `audio` (new `playUrl`) |
| `DELETE /api/v1/playback/sessions/{id}` | the player closed |
| `GET /api/v1/playback/hls/{id}/master.m3u8`, `…/video/index.m3u8`, `…/video/segment-{n}.ts`, `…/audio/{track}/index.m3u8`, `…/audio/{track}/segment-{n}.ts` | HLS |
| `GET /api/v1/playback/hls/{id}/att/{name}` | fonts for JASSUB |
| `GET /api/v1/playback/ocr/{trackId}.srt` | an OCR track (also offered on `direct`) |
| `POST /api/v1/playback/ocr` | ask for OCR of a track now (subtitle menu) |

Segment names match `^segment-\d{1,6}\.ts$`; track numbers are checked against the session's own
list. Nothing from the path reaches the filesystem.

### 7.5 Errors in plain words

| `errorCode` | Status | Message shown | Meaning (Spanish) |
|---|---|---|---|
| `NOT_PLAYABLE_HERE` | 422 | "This release's video ({reason}) can't play on this device. Pick another release." | El vídeo necesitaría conversión completa (fuera de alcance) |
| `NO_SEEK_INDEX` | 422 | "This file can't be repackaged for this device. Pick another release or another browser." | Sin índice para copiar el vídeo |
| `SOURCE_EXPIRED` | 410 | "The link to this episode expired. Press play again." | Caducó el enlace del debrid |
| `SOURCE_UNREADABLE` | 502 | "The server couldn't read this episode's file. Try another release." | La fuente falla |
| `SESSION_ENDED` | 404 | "This playback ended. Press play again." | Sesión cerrada |
| `SLOTS_FULL` | 409 | today's `LANES_FULL` text | Las 3 plazas en uso |
| `PASSWORD_REQUIRED` | 403 | "Set a server password to play in the browser from outside your home network." | Falta contraseña para uso remoto |

The browser maps `MediaError` 3/4 on a `direct` path to one automatic retry with the failing codec
marked unsupported (a new decision), then to these messages.

## 8. The browser player

### 8.1 First PR: direct play in the browser (steps 1–2)

- Mount `NativePlayer` outside Electron (`main-layout.tsx`); in the browser the playback type for
  streams becomes `browser`. On the server, in that first PR, `browser` is simply today's
  `nativeplayer` path (direct stream by Range, subtitle events over the websocket): **no
  transcoder, no infrastructure change**.
- Before starting, a quick check with `canPlayType` of the release's codecs (from the header the
  server already sends) gives a plain message when the browser can't play it ("This browser can't
  play DTS audio. Try another release, or Chrome/Edge."), instead of a black screen.
- Settings → "Torrent & Debrid Streaming": a new first choice **"Play in the browser
  (recommended)"**; "External player link" stays; the parked desktop player stays parked.
- `jassub` pinned exactly (today `^2.5.6`).

### 8.2 Capability detection (the main PR)

`client-profile.ts`: `MediaCapabilities.decodingInfo` (type `media-source`) for H.264 High
8-bit and High 10, HEVC Main10, AV1, and AAC, Opus, FLAC, AC-3, E-AC-3 with 2 and 6 channels;
`canPlayType` as the fallback and for MKV by URL (the Matroska-on-Chromium trick of
`codec-utils.ts`). Only `supported && smooth` counts. Cached per browser for a day.

### 8.3 Subtitles and tracks

- Drawn in the browser: ASS with JASSUB (fonts from `/att/`), PGS with the canvas renderer, text
  with media-captions. The OCR text track is offered too (useful to copy, search, or for the
  translation's result).
- Audio: `audioTracks[i].enabled` on `direct` (Chromium), HLS audio renditions on `remux`/`audio`;
  an undecodable track triggers the `PATCH`.

### 8.4 Remote use

Away from home through the tailnet, **only with a server password** (owner's decision). The
server's upload speed limits direct play from outside; a lower quality for mobile data needs the
later "full" rung (section 10).

## 9. The TV

The TV keeps direct play from the debrid link. A **separate TV PR** after the server's (one PR,
tested with GA Test):

- send `{"preset":"lg-webos"}` with the start;
- with an `audio` decision (DTS, TrueHD, FLAC 5.1), play the server's HLS URL (webOS plays HLS
  natively) instead of failing first;
- the relay fallback (MediaError 3/4 after the header was read) asks for a new decision;
- show OCR text tracks like any text track (`src/lib/player/mkv/mkv-demux.ts` skips image
  subtitles today; the OCR track arrives as an external text track, like translated ones);
- `streamFailureMessage` (`src/lib/player/direct-stream-format.ts`) says in plain words when the
  video can't play on the TV (Hi10p) and that another release will be tried.

## 10. Later option: full video conversion

Kept as a documented option, **not in this scope**. It would plug into the ladder as the `full`
rung (3.4) and serve: Hi10p on the TV, HEVC in browsers without HEVC, and **lower qualities
(720p/480p, an "Auto" quality) for mobile data**, which the owner wants later. What it needs,
recorded so nothing is lost:

- **GPU facts (public NVIDIA sources, 2026-12):**
  - NVENC session cap: **12 per system** on non-qualified (GeForce) GPUs, per the Video Codec
    SDK 13.1 application note and the support matrix; the RTX 3050 Laptop has 1 NVENC unit.
  - NVDEC on Ampere: H.264 **8-bit only**, HEVC 8/10/12-bit, AV1 8/10-bit. So Hi10p would be
    decoded on the CPU and encoded with NVENC.
- **Image:** NVIDIA's user-space libraries are glibc libraries and don't load in Alpine. Full
  conversion on the GPU would need a Debian base with jellyfin-ffmpeg 8.1.3-2
  (`jellyfin-ffmpeg8_8.1.3-2-trixie_amd64.deb`, sha256
  `82bd7422530740af738891c54b548eadf9bb572ff875976eddbe231e6f02482b`), `nvidia.com/gpu=all` and
  `NVIDIA_DRIVER_CAPABILITIES=compute,video,utility` in compose. A CPU-only `full` rung (libx264,
  available in Alpine's ffmpeg) is possible but heats the CPU.
- **A shared GPU and heat budget with translation:** fewer translation slots while converting,
  llama-swap `POST /api/models/pause`/`resume` when VRAM is short (the model + KV cache take ~3.7
  of the 4 GB), CPU/GPU temperature thresholds with hysteresis.
- **Owner-set limit of simultaneous conversions** (settings, applied without a restart, on the
  admin side), a quality ladder (Original/1080p/720p/480p, at most three tiers per session),
  fixed 4 s segments with forced keyframes (no source index needed), `SERVER_TOO_HOT` and
  `TRANSCODE_BUSY` errors.
- **No burned subtitles** even then: image subtitles reach the TV as OCR text.

## 11. Infrastructure on the mini PC

**No GPU and no image base change for this scope.** The CPU-only work runs on today's Alpine
image:

- Alpine's ffmpeg already has what the copy paths need: the Matroska demuxer, the MPEG-TS/HLS
  segment muxer and the native AAC encoder. The image smoke test (step 14) checks it.
- **Added to the image:** `tesseract-ocr` and `tesseract-ocr-data-eng`, `-fra`, `-spa` from Alpine's
  community repository, pinned to the version of the image's Alpine release (`=~5.5`), checked by
  the smoke test (`tesseract --version`, `tesseract --list-langs`). About +40 MB.
- **Compose:** no change. The `/tmp` tmpfs (8 GB) holds the HLS segments; copy segments of one
  episode take about the episode's size, removed when the session ends. The OCR SRT files go to
  the data volume (small: tens of KB per track).
- **CPU use:** repackaging and AAC encoding take a few % of one core per viewer; OCR takes one
  thread at low priority for 1–2 minutes per PGS track, paused when the CPU is at 90 °C.
- **Prerequisite shared with #368:** the blocking-sync shim on the translation container (heat).
- **Remote access:** Tailscale on the host (the owner's plan) and a server password.
- NixOS: no change.

## 12. Security

**Now (owner only, before #101):**

- Reach the server only over the LAN or the tailnet; never a public port or the VPS tunnel.
- **Browser playback from outside requires a server password** (owner's decision). A request
  from outside the LAN (Tailscale included) for the browser player without one answers
  `PASSWORD_REQUIRED`. The LAN keeps working as today.
- New routes go through the server password middleware; HLS and OCR URLs carry an HMAC token
  signed for the session prefix, valid for the session's life (max 12 h).
- Session ids are 128-bit random and belong to their viewer session and client id.
- The loopback source route accepts only `127.0.0.1`/`::1` **and** a per-session secret, and is
  not on the public router group.
- ffmpeg: protocol and format whitelists; no user text in its arguments.
- The PGS decoder reads untrusted data: bounds checks on every length, a cap on bitmap size
  (1920×1080) and on objects per display set, a fuzz test. Tesseract only ever gets PNGs the
  server made, with a timeout.
- The redactor of §4.6 bis for every URL; tests with a fake secret prove the debrid link never
  reaches ffmpeg's arguments, logs, events or answers; no client text names the debrid service.

**Before other people use it: #101 first** (the admin panel apart from the viewers' web). Per-user
limits come with the accounts.

## 13. Tests

### 13.1 Fixtures (generated, never copyrighted)

`scripts/fixtures/make-transcode-fixtures.sh` generates small (6 s) files with ffmpeg from
`testsrc2` + `sine`, deterministic, into a git-ignored folder; tests skip with a message without
ffmpeg, and a CI job installs ffmpeg and tesseract to run them.

| Fixture | How |
|---|---|
| H.264 8-bit + AAC | `libx264 -profile:v high -pix_fmt yuv420p`, `aac` |
| **Hi10p** + **FLAC 5.1** | `libx264 -profile:v high10 -pix_fmt yuv420p10le`, `flac -ac 6` |
| **HEVC 10-bit** + Opus | `libx265 -pix_fmt yuv420p10le`, `libopus` |
| **AC-3 5.1**, **E-AC-3** | `ac3 -ac 6`, `eac3` |
| DTS, TrueHD | `dca -strict -2`, `truehd -strict -2` |
| **ASS** with a font | a hand-written `.ass` + the repo's Roboto (Apache-2.0) attached |
| **PGS** (clean dialogue) | a Go test helper renders known sentences ("The quick brown fox…") with the repo's Roboto, white with a black outline, into a minimal `.sup` (PCS/WDS/PDS/ODS/END); ffmpeg copies it into the MKV (ffmpeg can't encode PGS) |
| **PGS** (sign-like) | the same helper: rotated coloured text at the top, two objects |
| No Cues | muxed to a pipe (`-f matroska pipe:1 > file`): no Cues on a non-seekable output |
| Sparse Cues | keyframes every 20 s |
| Cut-off file | truncated at 60 % |

### 13.2 Layers

- **Domain (pure):** `codecprivate` per profile byte; `source` per fixture header; `DecidePath`
  as a table (each fixture × TV and browser profiles × chosen tracks: path and reasons; the
  reserved `full` rung returns `NotPlayable`); a test that a fake extra rung plugs in at the end
  without changing the others; auto-select ranking (table of candidates per device).
- **Transcoder with real ffmpeg:** `remux` and `audio` on each fixture: segments ffprobe'd
  (video copied bit-exact, AAC channels, a keyframe at each segment start, durations); seeking
  to the middle; Cues keyframes equal ffprobe's; no-Cues fixture → `NO_SEEK_INDEX`.
- **Loopback source:** `httptest` debrid server with Range, 429 + `Retry-After`, 403/410 →
  `SOURCE_EXPIRED`, a stall; one download for two readers.
- **PGS and OCR:** the decoder against the helper's known bitmaps; fuzzing; OCR of the clean
  fixture recognises at least 95 % of the characters of the known sentences; the sign-like
  fixture is skipped or dropped, never shown wrong; the SRT timings equal the display sets'; the
  worker waits on a fake hot CPU and resumes; OCR runs once per file (second request served from
  storage).
- **Security:** fake secret never in arguments/logs/events/answers; path traversal and unknown
  tracks → 404; loopback route refuses non-loopback and a wrong secret; another session's token
  refused; outside request without a password → `PASSWORD_REQUIRED`.
- **Concurrency:** sessions map and OCR worker under `-race -count=20`.
- **HTTP:** golden answers of the new routes; old clients get exactly today's answers (the start's
  characterization goldens stay green).
- **Web (vitest):** profile detection with mocked `canPlayType`/`mediaCapabilities`; playback type
  choice; `MediaError` → message.
- **On the test server (manual, listed in the PR):** from a phone on mobile data through the
  tailnet, a direct-play release in Chrome; the same in Firefox (remux); a DTS release in Chrome
  and on the TV (audio, GA Test); a PGS-only release: OCR track on the TV and translated to
  Spanish; CPU temperature logged during OCR with translation running.

## 14. Steps (one commit each)

**PR 1 (first, small, so the owner can watch from outside soon):**

| # | Commit | Tests |
|---|---|---|
| 1 | `test(playback): generate sample videos for every format the server must handle` (fixture script, PGS helper, CI job) | the generator checks each file probes as expected |
| 2 | `feat(web): play torrent and debrid streams in the browser when the device can play the file as it is` (`NativePlayer` in the browser, playback type `browser`, settings choice, plain messages, password required from outside) | vitest: playback type, messages; server: `browser` behaves like `nativeplayer`, `PASSWORD_REQUIRED` from outside |

**PR 2 (#100 light, one piece):**

| # | Commit | Tests |
|---|---|---|
| 3 | `feat(playback): read the video's profile and bit depth and describe each file's tracks` | tables per profile byte and per fixture |
| 4 | `feat(playback): choose per device whether to play directly, repackage or convert only the audio` (profiles, TV preset, ladder with the reserved rung) | the decision table; extra-rung plug-in test |
| 5 | `refactor(transcoder): let several people use the server's repackaging at once` (sessions by id, local-file adapter) | existing cassette tests + multi-session, `-race -count=20` |
| 6 | `feat(transcoder): read debrid streams through the server's own cached reader` (loopback source, whitelists, `SOURCE_EXPIRED`) | httptest source, secret-leak tests |
| 7 | `feat(transcoder): repackage debrid streams and convert only their audio, seeking without downloading the whole file` (Cues keyframes, copy pipelines) | real-ffmpeg tests per fixture |
| 8 | `feat(transcoder): subtitles keep working while the server repackages the video` (side channel) | events equal the source's, dedupe after a seek |
| 9 | `feat(playback): browsers and the TV get a repackaged stream when they can't play the file as it is` (use case, `choosing_path`, routes, viewer slot, decision logs, errors) | httptest routes, start goldens unchanged for old clients |
| 10 | `feat(web): play repackaged streams and switch audio and subtitles in the browser` (capability detection, HLS session, "Playback info") | vitest |
| 11 | `feat(autoselect): pick releases this device plays as they are, and never drop one only for its subtitle language` | ranking tables per device |
| 12 | `feat(playback): read image subtitles from the video file` (PGS decoder, Cues-based or background read) | known bitmaps, fuzzing |
| 13 | `feat(playback): image subtitles become text the TV can show and the translation can translate` (Tesseract worker, storage table, track delivery, contract for `subtranslate`, heat wait) | OCR accuracy on the fixture, sign skipping, once per file, fake hot CPU |
| 14 | `build(docker): add text recognition for image subtitles to the server image` (tesseract + eng/fra/spa, smoke test of ffmpeg and tesseract) | image smoke job |
| 15 | `docs(playback): how browser playback, repackaging and subtitle recognition work` (feature page, plan marked done) | docs index and links checks |

**PR 3 (TV, after PR 2):** profile, HLS for `audio` decisions, relay asks for a decision, OCR
tracks, messages. About 3 commits.

## 15. Size

| Part | Commits | Estimate |
|---|---|---|
| PR 1: fixtures + browser direct play | 2 | **1–1.5 days** |
| PR 2: domain (3–4) | 2 | 1.5 days |
| PR 2: transcoder copy paths, source, subtitles, use case (5–9) | 5 | 3–3.5 days |
| PR 2: web, auto-select (10–11) | 2 | 1.5 days |
| PR 2: PGS + OCR + image + docs (12–15) | 4 | 2.5 days |
| **PR 2 total** | **13** | **about 8–9 working days** |
| PR 3: TV | 3 | 2 days + GA Test |
| Test-server checks with the owner | — | half a day |

## 16. Risks

| Risk | What covers it |
|---|---|
| Files without usable Cues can't be repackaged | `NO_SEEK_INDEX` with a plain message; auto-select ranks them lower for devices that need a copy path |
| The cached reader serving several readers at different offsets (video, audio, OCR) | tested in step 6; if needed, the audio is muxed in the video pipeline for remote sources (one ffmpeg per head) |
| OCR quality on decorated subtitles | confidence threshold, sign skipping, the track marked automatic, a real text track always preferred |
| OCR without subtitle Cues needs one full background read per file | done once per file, paced, starting at the playback position; stored for good |
| CPU heat with translation | the blocking-sync shim (prerequisite), OCR on one low-priority thread that waits at 90 °C |
| Browser detection says "probably" and playback fails | one automatic retry with a new decision, then a plain message |
| Overlap with #368 in `playback` | #368 merges first; OCR feeds `subtranslate` through a contract, no change to its scheduler |
| Hi10p releases stay unplayable on the TV | ranked last; the later `full` rung (section 10) is the fix when the owner wants it |

## 17. Owner decisions and remaining questions

**Decided by the owner (2026-12-25):**

- The light version above; direct play in the browser ships first as its own PR.
- No burned subtitles; image subtitles become text by OCR.
- Auto-select ranks and never excludes; language is not a reason to drop a release.
- Full video conversion and an "Auto" quality: later (section 10).
- A server password is required for browser playback from outside.
- Owner-only use is fine before #101.

**Defaults chosen in this plan (say so if you want another):** OCR languages English, French
and Spanish; OCR on by default when a release has only image subtitles in a useful language; the
OCR of the next episode starts when "prepare the next episode" (#368) picks it.

**Remaining questions:** none.
