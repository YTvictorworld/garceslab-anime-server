# Watching torrent and debrid streams in the browser
<!-- summary: The browser plays torrent and debrid streams in the page when it can play the release as it is (no conversion), checks first and explains when it can't, under the server's existing access rules (the tailnet counts as home); which formats play in Chrome, Edge and Firefox -->

Since #372 (the first step of #100), a web browser plays torrent and debrid episodes **in the
page**, with the same player as the desktop app: subtitles (ASS with the file's fonts, SRT, PGS),
the audio menu, seeking. Before, a browser always fell back to "open in an external player". The
server doesn't convert anything yet: the browser plays the file **as it is**, so it only works when
the browser can decode the release's video and audio. Repackaging and audio conversion on the
server come next (#100, PR 2).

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

## Tests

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
