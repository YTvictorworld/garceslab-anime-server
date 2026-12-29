# Watching torrent and debrid streams in the browser
<!-- summary: The browser plays torrent and debrid streams in the page: as they are when it can, and for debrid streams repackaged or converted by the server with a quality menu (Original, 1080p, 720p, 480p, Auto; Auto away from home); checks first and explains when it can't, under the server's existing access rules (the tailnet counts as home); which formats play in Chrome, Edge and Firefox -->

Since #372 (the first step of #100), a web browser plays torrent and debrid episodes **in the
page**, with the same player as the desktop app: subtitles (ASS with the file's fonts, SRT, PGS),
the audio menu, seeking. Before, a browser always fell back to "open in an external player".

A **torrent** episode plays **as it is**, so it works when the browser can decode the release's
video and audio. A **debrid** episode (since #100 PR 2) plays as it is when it can, and otherwise
the server **repackages** it, **converts its audio**, or **converts its video** to a lower quality
on the GPU, with a quality menu for watching away from home ([below](#lower-qualities-and-auto-debrid-streams-100-pr-2)).
Image subtitles also become text tracks ([Image subtitles to text](image-subtitle-ocr.md)). The
owner's side (the graphics card, the conversion limit, heat) is in
[Video conversion and subtitle recognition](../getting-started/video-conversion.md).

## What the person using the app sees

- **Settings → Playback → Torrent & Debrid Streaming** has a new first choice, **Play in the
  browser (recommended)**, the default on a device that never chose. "External player link" stays,
  and a browser that picked it in Settings keeps it. The choice is stored only when someone picks
  it, so a browser that was only using the old default (the external player link, never stored)
  now plays in the browser after the update: the owner chose this. To go back, pick "External
  player link" once. **Play externally** stays in an episode's menu. The desktop app is unchanged
  (its built-in player switch decides).
- Pressing play: the player opens, "Checking that this browser can play the episode...", then the
  episode plays.
- When the browser can't play the release, the player says so in plain words, instead of a black
  picture or a silent video:
  - *This browser can't play this release's audio (DTS 5.1). Pick another release or open it in an
    external player.*
  - *This browser can't play this release's video (HEVC 10-bit). Pick another release or watch it
    on the TV.* (the TV advice only when the TV plays that format)
  - *This browser can't open this release's file type (MKV). Try Chrome or Edge. Pick another release
    or watch it on the TV.*

  With an external player link set, an **Open in external player** button starts the same episode
  there. The server's stream is ended as soon as the message shows, so the viewing slot is free.
- **Audio tracks:** Chrome, Edge and Firefox play one audio track of a file (the first one they can
  decode); only Safari and the desktop app can switch. In those browsers the audio menu says so
  ("This browser plays one audio track: Japanese. To switch the audio, watch on the TV or in an
  external player."). Tracks a browser can't decode are marked "(can't play here)". When the
  release's **first** audio track can't play, both Chrome and Firefox skip to the next one they can
  decode (measured with `h264-dts-then-aac.mkv`: both played the AAC track's 1 kHz tone, not the
  DTS one), so the player says so when it starts: *"This browser can't play this release's first
  audio track, English (DTS 5.1), so it plays the Japanese (AAC) track instead."* Switching in
  every browser comes with the server's repackaging (#100, PR 2).

Settings → Playback, before and after:

![Before: only the parked desktop player and the external player link](../images/browser-playback-settings-before.webp)
![After: "Play in the browser (recommended)" first](../images/browser-playback-settings-after.webp)

The player in Chromium with the generated test videos: ASS subtitles with the file's font (a
dialogue line and a slanted sign), PGS image subtitles, the audio menu of a two-track file, and the
message for a DTS release:

![ASS subtitles with the attached font](../images/browser-playback-ass.webp)
![PGS image subtitles](../images/browser-playback-pgs.webp)
![The audio menu in a browser that plays one track](../images/browser-playback-audio-menu.webp)
![The message for a release whose audio the browser can't play](../images/browser-playback-cant-play.webp)

## Lower qualities and Auto (debrid streams, #100 PR 2)

Away from home the connection to the server is often slower than a release needs (about 3.8
Mbps from outside against about 8.8 Mbps for a typical 1080p release), so a **debrid** stream in
the browser now lets the server decide how it plays on this browser, and the player gets a
**quality menu**. Torrent streams and the desktop app are unchanged.

- **Settings → Quality** in the player: **Auto, Original, 1080p, 720p, 480p**, only the ones the
  episode offers (never above the release's own size: a 720p release offers 720p and 480p).
  Original shows the release's bitrate next to it ("about 9 Mbps"), so it is clear why it may
  stall away from home. Picking one asks the server for a new decision and the episode continues
  from the same moment.
- **The menu during direct play** (owner decision 2026-12-27): a debrid episode the browser plays
  as it is also has **Settings → Quality**, on **Original** ("Playback info" says it plays
  directly): Auto, Original (with the file's bitrate) and the converted qualities the video
  allows. Picking another one than Original starts the episode again through the server with
  that quality, same release and file, at the same moment; the pick is remembered for this
  network as in a playback session (the player asks the server which network it sees:
  `GET /api/v1/playback/network`).
- **Direct play that stalls** (same stall rule as Auto's original below) starts again through the
  server on **Auto**, converted under the original's bitrate (the start's `originalStalled`), at
  the same moment, with "This connection can't carry the original quality; it continues on
  Auto." and the stored speed hint lowered. Once per episode: if the server has no conversion
  slot and plays the original again, a second stall only gets the hint. When Original was picked
  on this network in this browser it is respected, with a one-time hint: "This is stalling: pick
  Auto or a lower quality in Settings → Quality."
- **Auto** plays the **original** when the connection carries it, so the graphics card is used
  only when it is needed: when the last speed the player measured to the server is at least
  **1.5 times the release's bitrate** (a 50% margin; an 8.8 Mbps release needs 13.2 Mbps) and the
  server can play the original by repackaging it (copying the video, on the CPU), the menu shows
  **"Auto (Original)"**. Auto's original is always a repackaged stream, never direct play, so the
  quality menu stays and the player can step down. When the speed is measured and too low, Auto
  converts as before and the player switches between the converted qualities by the measured
  speed; the menu shows the one playing now, "Auto (720p)".
- **Auto when the speed isn't known yet** (the first episode in this browser, or a release whose
  bitrate the server can't read): the original plays first, and **if it stalls** (two waits for
  data within a minute, or one wait of 6 s; a wait right after a seek only when it lasts 10 s; the
  original not starting within 12 s of its first data; nothing counts while paused) the player asks the server to
  convert and continues at the same moment on a converted quality below the original's bitrate.
  Once the original stalled, Auto stays converted for the rest of the episode, and the browser
  lowers its stored speed hint under the original's bitrate, so the next episode on this
  connection starts converted (the speed measured then replaces the hint). If the
  server can't convert right then, the original goes on with the usual notice and the player
  checks every 30 seconds, as below.
- **Where it starts:** on **Original at home** (the LAN) and on **Auto away from home** (the
  tailnet and the internet). A quality the person picks is remembered by the browser **for where
  it was picked**, at home or away, and asked for on the next episode there: Original picked at
  home doesn't follow the laptop to the tailnet, where it would stall (the start sends both picks,
  `qualityByNetwork`, and the server uses the one for the network it sees the device on).
- **When the server can't convert right now** it plays the original if this browser can, and says
  why in a short message over the player that also stays in the menu and in **Settings → Playback
  info**: "The server is converting other videos right now, so this plays at the original
  quality.", "The server is too hot to convert video right now, so this plays at the original
  quality." or "This server can't make lower qualities right now." On Auto the player checks every
  30 seconds and moves to a converted quality once the server has a free conversion slot. When the
  original can't play here either, the start waits up to 60 s for a slot ("Waiting for the server
  to free a conversion slot (1 ahead)") and then shows a plain error.
- **Settings → Playback info** shows the quality, the notice and why the server plays it this way
  (for example "Auto quality chosen; the server converts the video").
- **Audio tracks:** a repackaged or converted episode lists every audio track of the file, so the
  audio menu switches tracks in Chrome and Firefox too. When a debrid episode plays **directly** in
  a browser that plays only one track (Chrome, Firefox), the audio menu lists the tracks anyway:
  picking another one starts the episode again through the server, repackaged (or with that
  track's audio converted), at the same moment. Chromium counts as playing one track even when
  it exposes the media element's `audioTracks` (it doesn't switch a Matroska file's tracks: on
  the test server the video went back to 0:00 with the first track still playing), and so does a
  browser whose check gave no answer (`audio-switch.ts`).
- **When the server ends this device's playback** (the same profile started playing on another
  device, the owner stopped it in Settings → Profiles, the profile was deleted): the player stops
  and says so ("This profile started playing on another device.") instead of playing on what it
  had buffered (`session-ended.ts`, the `viewer-session-ended` event), and the server ends that
  episode's relayed playback. A session that expires (45 s disconnected, or 15 min without a
  request: the browser is gone, a closed tab says nothing) ends the relayed playback too; an open
  player, paused or not, asks the server something every 4 minutes so its session doesn't expire
  (not after two hours paused: a forgotten tab gives its slot back).
- **A release the browser said it plays but can't** (the player's error "can't decode" or "not
  supported" during direct play): the episode starts again through the server, same release and
  file, at the same moment. When the error came after the file's metadata loaded (real evidence
  of a decode failure), the codec that failed is left out of the capabilities for that restart,
  so the server repackages or converts it; it is stored in the browser's capabilities (for the
  rest of their day) only when the same codec fails again on another episode. An error before
  the metadata (often an HTTP error of the stream) just starts again as it was. Once per episode;
  a second failure shows the message as before.
- **The TV** has no quality menu: it is at home and plays the original.

![Settings with the Quality entry, on Auto](../images/browser-quality-settings-menu.webp)
![The quality menu on Auto, playing the 720p quality](../images/browser-quality-menu-auto.webp)
![The quality menu when the server has no free conversion slot](../images/browser-quality-menu-notice.webp)
![Playback info](../images/browser-playback-info.webp)

(Screenshots: the web built from this branch, in Chromium at 1920×1080, playing generated test
streams with the connection limited to 3.8 and 8 Mbps; the server's answers about the playback
were simulated, since the development machine has no GPU.)

### The admin's settings

**Settings → Transcoding / Direct Play → Video conversion (debrid streams in the browser)** shows
the server's self-check ("Video conversion: ready (NVIDIA GeForce RTX 3050 Laptop GPU, driver 595.71.05)", or why
not), how many conversions run now against the limit, and the temperatures the heat guard reads.
It sets **Videos converted at once** (default 2, 0 turns conversion off, at most 32) and the
temperatures at which no new conversion starts and at which they start again (CPU 85/75 °C, GPU
82/72 °C by default). A setting never changed stays unset, so it follows the server's default;
values the server would refuse are explained before saving. Changes apply to the next conversion,
without a restart. More in the [owner's guide](../getting-started/video-conversion.md).

![Before: no video conversion section](../images/video-conversion-settings-before.webp)
![After: the Video conversion section](../images/video-conversion-settings-after.webp)

(Simulated: the screenshot was taken on a development machine without a GPU, with the status an
RTX 3050 Laptop would report; a real one from the test server replaces it later.)

### How it works

1. A debrid start in a browser with "Play in the browser" asks for the playback type `browser`
   (`chooseDebridStreamPlaybackType` in `entry/_lib/stream-playback-type.ts`) and sends the
   browser's **capability profile** and, when the person chose one before, the **quality**
   (`_features/native-player/client-profile.ts`, `client-profile-env.ts`). The profile asks
   MediaCapabilities (`media-source`, only "supported and smooth" counts) about H.264 up to High 10,
   HEVC Main and Main 10, AV1, and AAC, Opus, FLAC, AC-3, E-AC-3 and MP3 in stereo and 5.1, with
   `canPlayType` as the fallback; a browser that opens Matroska itself is also asked about each
   codec inside Matroska (Firefox plays FLAC in MP4 but not in MKV). It is kept for a day; the
   last speed hls.js measured to this server goes with it as the bandwidth hint.
2. The server plays the file directly (PR 1's path, with the same check in the browser) or opens a
   **playback session** (repackaged, audio converted or video converted). For a session the player
   gets an HLS stream (`/api/v1/playback/hls/{id}/master.m3u8`), skips the browser check and reads
   the session (`GET /api/v1/playback/sessions/{id}`): the qualities, the notice, the reasons
   (`native-player.tsx`, `playback-quality.ts`).
3. A quality change is `PATCH /api/v1/playback/sessions/{id}` with `{quality}`; the answer has the
   new stream address, and the player reloads it at the same position. When Auto plays the
   original (the session's `quality` is `auto` and its `path` isn't `full`), the player watches
   for stalls (`original-stall.ts`) and sends `{quality: "auto", originalStalled: true}` once; the
   server keeps the stall with the session's request, so Auto stays converted afterwards. Every 30 s the player asks
   for the session again: it keeps a paused session alive (the server ends one nobody asked
   anything of for 60 s) and, on Auto stepped down to the original, it asks for Auto again once
   `GET /api/v1/playback/conversion` says a slot is free and the server isn't too hot.
4. **Starting again** (§9.3 and §8.5): a debrid start in a browser leaves the player an action
   that starts the same episode again (`nativePlayer_restartStreamAtom`, set in
   `handle-debrid-stream.ts`; `stream-restart.ts`). For another audio track it sends the start's
   new `audioTrack` (the server's decision then repackages, its master playlist marking that
   track `DEFAULT=YES` and listing it first, since the browser doesn't pick tracks
   itself); after a media error 3 or 4 it first takes the failing codec out of the stored profile
   (`failingCodec`, `withoutCodec`, `markCodecUnsupported` in `client-profile.ts`: the video's when
   no picture was decoded, else the audio track playing). The new playback continues at the
   position the old one had.
5. The quality menu is an entry of the player's settings menu
   (`video-core/video-core-playback-quality.tsx`); the player's own HLS quality button is hidden
   for a session, since the quality is chosen on the server.

A client tells whether the server has these playback sessions from `GET /api/v1/status`:
`"capabilities": {"serverConversion": true}` (in the restricted status too). Whether it can
convert right now is `GET /api/v1/playback/conversion`.

## Which releases play directly

Measured with the [generated test videos](../development/test-videos.md) in Chromium 155 and
Firefox 158 on Linux (each file played, and the check's answer compared with what really played):

| Release | Chrome / Chromium | Firefox | Edge on Windows |
|---|---|---|---|
| H.264 8-bit + AAC, Opus or FLAC 2.0, in MKV or MP4 | plays | plays (FLAC: see below) | plays |
| H.264 High 10 (Hi10p) | plays (software decoding) | message | depends on the PC |
| HEVC (8 or 10-bit) | message (plays only with HEVC hardware) | plays on Linux (system decoders) | plays with the HEVC extension |
| AC-3 or E-AC-3 audio | message (the video would play silent) | message | plays (Dolby support) |
| DTS or TrueHD audio | message | message | message |
| FLAC 5.1 | plays (downmixed) | message (Firefox can't play FLAC inside MKV) | plays |
| ASS, SRT, PGS subtitles, no seek index, sparse seek index | plays | plays | plays |

Edge on Windows is not measured here; the check asks the browser itself, so the table is only a
guide: whatever the browser answers is what happens.

## How it works

1. In a browser with "Play in the browser", the stream start asks for the playback type
   `nativeplayer`, as the desktop app does (`entry/_lib/stream-playback-type.ts`). The server
   plays it through its direct stream path (`/api/v1/directstream/stream?id=…` with Range, the
   subtitle events and fonts as for the desktop app); nothing changes on the server's side of
   playback.
2. The player (`_features/native-player/native-player.tsx`, now mounted outside the desktop app
   too) gets the `watch` event with the release's Matroska header. Before loading the stream it runs
   `checkBrowserPlayback` (`browser-playback.ts`):
   - the **container**: a browser that opens Matroska itself (Chrome and Firefox answer `maybe` for
     `video/x-matroska`) is asked about each codec **inside Matroska** (Firefox plays FLAC in MP4
     but not in MKV); an older Chromium that doesn't say so is asked about MP4/WebM with
     MediaCapabilities and `canPlayType` (its WebM reader opens MKV); other browsers get the MKV
     message;
   - the **video**: the codec string is built from the codec data the server sends (the H.264
     profile byte, 110 for Hi10p; the HEVC profile, 2 for Main 10);
   - the **audio**: at least one track must decode.
3. An error of the video element later (a release that passed the check but still fails) is also
   shown in plain words, and server errors are shown without links or the debrid service's name
   (`sanitizeServerError`). The console logs the stream's id, never its address.
4. Error toasts never show a raw code: the coded errors a client can get (`STREAM_START_SUPERSEDED`,
   `STREAM_START_SESSION_ENDED`, `VIEWER_*`, `PLAYBACK_ACTIVE`, `TV_UPDATER_*`,
   `SEARCH_RATE_LIMITED`, an unknown `CODE: detail`) and the access checks' refusals (a device on
   the internet without a server password gets "This server only answers devices at home or on your
   tailnet. To use it from anywhere else, set a server password first.") are mapped to plain
   sentences (`lib/server/server-error-messages.ts`, used by every request's error toast). Whatever the
   error's shape, a code's detail included, links, token parameters and debrid service names are
   removed before it is shown (`scrubSensitiveText`).

## Who can watch: the server's existing access rules

Browser playback uses the server's existing access rules; this change adds none:

- **The home network and the tailnet (Tailscale) are the same.** Tailscale is the owner's own way
  to reach the server from outside, not a way to share it, so a tailnet device starts a stream
  exactly like a device at home, with or without a server password (decided in #308, locked by the
  #352 tests and by the route-response golden, section "stream starts with a body that parses").
- **Without a server password, a device on the internet is refused** by the media access check
  (`403 this action requires either a server password or a trusted local origin`), as before.
- **With a server password**, every request needs it, as before.
- **The TV doesn't change.** The TV app isn't touched, and the server's own code isn't either
  (only test helpers and tests were added; the Docker image now also ships the browser's subtitle
  renderer files): the TV sends the same requests and gets the same answers.

The future rule is a password (an account) for remote viewers, once there are accounts and the
admin panel is separate from the viewers' web (#101).

## The password page

On a server with a password, the web shows "Password required" (`/public/auth`); after the
password it goes back to the home page of **the same server it was loaded from** (an SSH tunnel on
`localhost`, the LAN address, the tailnet address), never another host: every navigation of the
password flow goes through `lib/server/same-origin.ts`, which turns any target on another origin
into this origin's home page. The web's server address is always the page's own
(`getServerBaseUrl`); no other server address is stored.

The server's log no longer shows `GET /public/auth` (or any other page) as a 404 error: the page
was always served (200), but the request logger ran after the router's 404 and before the static
files' fallback to the web page.

## The subtitle renderer in the Docker image

ASS and SRT subtitles are drawn by JASSUB (libass in a web worker), whose worker and WebAssembly
files the web build serves from `/jassub/`. The Docker image left them out (`.dockerignore` excluded
`seanime-web/public/jassub`, and the files the web build regenerates there didn't reach its output), so in a
browser served by the image the renderer never started and no ASS or SRT subtitle showed; the
desktop app has its own copy and wasn't affected. The files are committed and now go into the image;
`jassub` is pinned to the exact version they were built from (2.5.6).

## Older ASS tracks and the starting subtitle track

**Tracks with a short [Events] Format.** Matroska stores each ASS/SSA line as "ReadOrder," plus
the fields of the track's own `[Events]` `Format:` line, without Start and End. Seanime assumed the
standard nine (Layer, Style, Name, MarginL, MarginR, MarginV, Effect, Text) and dropped every
line with fewer, so a release whose track says `Format: Layer, Start, End, Style, Text` (stored as
`11,0,Default,C-Call an ambulance!`) showed no subtitles at all, without an error. The server now
splits each line by the track's own Format (`internal/shared/assfmt`), keeps the commas in the
text, falls back to the standard layout without a header, never drops a shorter line (its last
field is the text) and removes a trailing NUL. The subtitle translation reads lines the same way.

**The track the player starts on.** Within a preferred language the player takes the full
dialogue first (a default track that isn't forced, then any that isn't forced) and a forced track
(signs and songs only) only when it is the language's only one; Seanime took the forced one first.
When no preferred language matches, it takes the file's default track only if it isn't forced,
else none (no forced track in a language you didn't ask for, no random first track)
(`video-core-subtitle-pick.ts`). The ASS events also get their margins and read order again: the
server sends `marginl`, `readorder`… in lower case and the player read `marginL`, `readOrder`.

## Security details

The stream's address the browser gets is the server's own (with the server's signed token when a
password is set); the debrid link stays on the server, as for the desktop app
(`directstream/token_leak_test.go`).

A playback session's playlists and segments (`/api/v1/playback/hls/{id}/…?token=…`) are opened
by the session's own token, which is bound to the session, the device that opened it and these
paths, and lasts the session's life (at most 12 h). Every child playlist and segment address in
the playlists carries the same token. The token is a bearer token: on its own it opens that
session's playlists and segments until the session ends (at most 12 h), so a player that sends no
header and no cookie (the TV's native HLS player, or a video element in an app loaded from
`file://`) needs nothing else, and gets no identity cookie from these requests. The device match
applies only when a request names its device with the `X-Seanime-Client-Id` header: then it must
be the session's device. The client id cookie doesn't count here (#397): it is the browser's,
while a session is a browser tab's ([each tab is its own device](web-tabs-as-devices.md)). A wrong, expired or other
session's token gets `401` from the password check (with a server password) or the "playback
ended" answer (`404`). These routes need no profile, and their CORS answer allows any origin
without credentials (the TV's app has the `null` origin); the other routes keep the trusted
origins.

## Tests

- Web (vitest), the quality menu (#100 PR 2): `client-profile.test.ts` (the profile from fake
  Chrome, Firefox, an older Chromium, Edge and Safari; "supported and smooth"; kept for a day),
  `stream-restart.test.ts` (the failing codec from the generated test videos' headers, taken out of
  the stored profile; when a restart applies), `playback-quality.test.ts` (the menu's entries and labels, Original at home and Auto away,
  "Auto (Original)", the remembered choice, the notices, when Auto asks again),
  `original-stall.test.ts` (when Auto's original counts as stalling: two waits within a minute, one
  of 6 s, not at the start or after a seek), `stream-playback-type.test.ts` (debrid
  starts ask for `browser`), `server-error-messages.test.ts` (the playback error codes).
- Web (vitest): `browser-playback.test.ts` runs the check against the real headers of the generated
  test videos with fake browsers modelled on the measurements above (Chrome, Firefox, an older
  Chromium, Edge with the extensions, Safari), the messages, the advice (TV or external player), and
  that no message names the debrid service or shows a link; `stream-playback-type.test.ts` covers
  the playback type choice (browser, external player, "Play externally", the desktop app
  unchanged).
- Go: the route-response golden (`internal/host/route_responses_characterization_test.go`) sends
  the torrent and debrid stream starts a real body with `nativeplayer` from the home network, the
  tailnet and the internet, on a server without a password: the tailnet answers as the home network,
  the internet gets 403.
- The generated test videos: [Generated test videos](../development/test-videos.md).
