# The browser plays torrent and debrid streams when it can play the release as it is (#372)

Date: 2026-12
Files: `.dockerignore`, `internal/host/routes.go`, `seanime-web/src/lib/server/same-origin.ts`, `seanime-web/src/app/public/auth/server-auth.tsx`, `seanime-web/src/app/(main)/_features/native-player/`, `seanime-web/src/app/(main)/_features/layout/main-layout.tsx`, `seanime-web/src/app/(main)/entry/_lib/stream-playback-type.ts`, `seanime-web/src/app/(main)/entry/_containers/debrid-stream/_lib/handle-debrid-stream.ts`, `seanime-web/src/app/(main)/entry/_containers/torrent-stream/_lib/handle-torrent-stream.ts`, `seanime-web/src/app/(main)/_atoms/playback.atoms.tsx`, `seanime-web/src/app/(main)/settings/_components/playback-settings.tsx`, `seanime-web/src/app/(main)/_features/video-core/video-core.tsx`, `seanime-web/src/app/(main)/_features/video-core/video-core-audio-menu.tsx`, `seanime-web/src/app/(main)/_features/media-core/media-core-overlays.tsx`, `seanime-web/src/lib/server/server-error-messages.ts`, `seanime-web/src/api/client/requests.ts`, `internal/host/route_responses_characterization_test.go`, `internal/testutil/pgsfixture/`, `scripts/fixtures/`, `docs/features/browser-playback.md`, `docs/development/test-videos.md`

## 2026-12 (playback: watching streams in the browser, #372, first step of #100)

- **The browser's own player for streams** (`native-player/`, `main-layout.tsx`,
  `stream-playback-type.ts`, the two stream start hooks, `playback.atoms.tsx`,
  `playback-settings.tsx`): Seanime played torrent and debrid streams in its built-in player only
  inside the desktop app; a browser always used the desktop media player or the external player
  link. Now the player is mounted in a browser too, "Play in the browser (recommended)" is the
  default streaming choice there, and the stream starts as `nativeplayer` (the server's direct
  stream path, unchanged). See `docs/features/browser-playback.md`; tests in
  `stream-playback-type.test.ts`.
- **"Can this browser play it?" before playing** (`browser-playback.ts`, `native-player.tsx`,
  `video-core-audio-menu.tsx`, `video-core.tsx`, `media-core-overlays.tsx`): Seanime loaded the
  stream and showed a black picture, a silent video or "Video playback error occurred. (Code: 4)".
  Now the release's header is checked with MediaCapabilities and canPlayType first and a plain
  message says what can't play and what to do (with an "Open in external player" button when a link
  is set); media errors and server errors are shown in plain words, without links or the debrid
  service's name; the console no longer logs the stream's address; the audio menu says when the
  browser plays only one track. Error toasts map coded errors ("CODE: …") and the access checks'
  refusals to plain sentences (`server-error-messages.ts`, `requests.ts`). Tests in
  `browser-playback.test.ts`, `server-error-messages.test.ts`.
- **Who can watch** (`internal/host/route_responses_characterization_test.go`): no new access
  rule; the server's existing checks apply (the tailnet counts as the home network, the internet
  needs a server password). The route-response golden now locks the torrent and debrid stream
  starts with a real `nativeplayer` body from the home network, the tailnet and the internet.
- **Generated test videos** (`scripts/fixtures/make-transcode-fixtures.sh`,
  `internal/testutil/pgsfixture/`, `matroska/fixtures_test.go`, CI's "Media fixtures" job): small
  generated files for every format (H.264, Hi10p, HEVC 10-bit, AC-3, E-AC-3, DTS, TrueHD, FLAC 5.1,
  ASS, SRT, PGS, no seek index), with a PGS writer since ffmpeg can't encode PGS. See
  `docs/development/test-videos.md`.
- **ASS and SRT subtitles in a browser served by the Docker image** (`.dockerignore`): the image
  left out the subtitle renderer's worker files (`/jassub/` answered with the web page), so no ASS
  or SRT subtitle showed in a browser; they are included now, and `jassub` is pinned to 2.5.6 (was
  `^2.5.6`), the version they were built from.
- **The password page and the log** (`internal/host/routes.go`, `same-origin.ts`, `server-auth.tsx`,
  `server-data-wrapper.tsx`, `simple-auth-wrapper.tsx`, `requests.ts`): the password flow's
  navigations always stay on the page's own origin (`same-origin.test.ts`), and page loads of the
  web interface are no longer logged as "404" errors (`web_page_log_test.go`).
