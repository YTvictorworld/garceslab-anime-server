# Watching torrent and debrid streams in the browser
<!-- summary: The browser plays torrent and debrid streams in the page when it can play the release as it is (no conversion), checks first and explains when it can't, needs the server password from outside the home network; which formats play in Chrome, Edge and Firefox -->

Since #372 (the first step of #100), a web browser plays torrent and debrid episodes **in the
page**, with the same player as the desktop app: subtitles (ASS with the file's fonts, SRT, PGS),
the audio menu, seeking. Before, a browser always fell back to "open in an external player". The
server doesn't convert anything yet: the browser plays the file **as it is**, so it only works when
the browser can decode the release's video and audio. Repackaging and audio conversion on the
server come next (#100, PR 2).

## What the person using the app sees

- **Settings → Playback → Torrent & Debrid Streaming** has a new first choice, **Play in the
  browser (recommended)**, the default on a device that never chose. "External player link" stays,
  and so does **Play externally** in an episode's menu. The desktop app is unchanged (its built-in
  player switch decides).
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
  external player."). Tracks a browser can't decode are marked "(can't play here)". Switching in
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

## Security: the server password from outside the home network

Watching through the server from outside the home network **needs a server password**. A start
of a stream played through the server (playback type `nativeplayer`, the browser's or the desktop
app's player) from an address that isn't this machine, a private LAN address or a link-local one is
refused with `403 PASSWORD_REQUIRED: To watch from outside your home network, set a server password
first.`, before it takes a viewing slot. **The tailnet counts as outside**: its IPv4 range
(100.64.0.0/10) and its IPv6 range (`fd7a:115c:a1e0::/48`, a private range, but reachable from
anywhere) are refused without a password. A forwarded address (`X-Forwarded-For`) counts only from a
trusted proxy. With a password set, the password middleware has already checked the request, so the
start goes on. The TV's starts (the device plays the link) and every start from the home network are
unchanged.

The check is the security module's `GuardRemoteServerPlayback`
(`internal/modules/security/webapi/remote_playback.go`), passed to the playback routes as a port
(`RemotePlaybackGuard`) and used by `POST /api/v1/debrid/stream/start` and
`POST /api/v1/torrentstream/start`.

## The subtitle renderer in the Docker image

ASS and SRT subtitles are drawn by JASSUB (libass in a web worker), whose worker and WebAssembly
files the web build serves from `/jassub/`. The Docker image left them out (`.dockerignore` excluded
`seanime-web/public/jassub`, and the files the web build regenerates there didn't reach its output), so in a
browser served by the image the renderer never started and no ASS or SRT subtitle showed; the
desktop app has its own copy and wasn't affected. The files are committed and now go into the image;
`jassub` is pinned to the exact version they were built from (2.5.6).

## Security details

The stream's address the browser gets is the server's own (with the server's signed token when a
password is set); the debrid link stays on the server, as for the desktop app
(`directstream/token_leak_test.go`).

## Tests

- Web (vitest): `browser-playback.test.ts` runs the check against the real headers of the generated
  test videos with fake browsers modelled on the measurements above (Chrome, Firefox, an older
  Chromium, Edge with the extensions, Safari), the messages, the advice (TV or external player), and
  that no message names the debrid service or shows a link; `stream-playback-type.test.ts` covers
  the playback type choice (browser, external player, "Play externally", the desktop app
  unchanged).
- Go: `internal/modules/security/webapi/remote_playback_test.go` (home network, tailnet IPv4 and
  IPv6, public, forwarded addresses, with and without a password),
  `internal/modules/playback/webapi/remote_playback_test.go` (both start routes refuse before doing
  anything) and `internal/host/remote_playback_test.go` (through the real routes: no viewing slot
  taken, the TV's start unchanged, the home network and the password let it through).
- The generated test videos: [Generated test videos](../development/test-videos.md).
