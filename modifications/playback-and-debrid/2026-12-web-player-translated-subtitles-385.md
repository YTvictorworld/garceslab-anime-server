# The web player shows the server's Spanish translation as a subtitle track (#385)

Date: 2026-12
Files: `internal/modules/playback/application/debridstream/`, `internal/modules/playback/module.go`, `internal/modules/subtranslate/`, `internal/events/events.go`, `seanime-web/src/app/(main)/_features/native-player/`, `seanime-web/src/app/(main)/_features/video-core/video-core-subtitles.ts`, `seanime-web/src/lib/subtranslate/`, `seanime-web/src/lib/server/ws-events.ts`, `docs/features/subtitle-translation.md`, `internal/modules/system/webapi/status.go`, `docs/features/browser-playback.md`, `docs/features/image-subtitle-ocr.md`

## 2026-12 (translated track in the web player, #385)

- **The built-in player is told its file's translation** (`debridstream/stream_events.go`,
  `start_stream.go`): Seanime's built-in player never got anything about the file it played
  besides the "watch" event. After a debrid stream starts in it, the server now sends
  `native-player-subtitle-translation` (media, episode and the translation state; never the link
  or the debrid service) to the client that started it, in the background, bounded at 2 minutes
  and cancelled when that stream stops or is replaced, or the server stops. Tests in
  `native_translation_test.go`.
- **A replaced stream's late answer doesn't take the device away from its new file**
  (`subtranslate/module.go`, `application/enqueue.go`): the "stream ready" work of a device is
  cancelled by its next stream or when it leaves the player, a cancelled request joins no job, and two requests for the same
  file read its header once. Tests in `ready_work_test.go` and `late_status_test.go`.
- **The subtitle manager takes tracks added later without switching to them, and lines that
  replace earlier ones** (`video-core-subtitles.ts`): `addEventTrack(track, { select: false })`
  (Seanime always selected an added track), `upsertSubtitleEvents` (same id: replaced and redrawn),
  `setTrackLabel`, the styles of every event track, not only the file's; a replaced line on screen
  is updated in place (`video-core-rendered-events.ts`, tested) instead of redrawing the track;
  the menu, the keyboard and the "set subtitle track" command record a hand pick.
- **The translated track** (`native-player/native-player-translation.ts`,
  `use-native-player-translation.ts`, `lib/subtranslate/player-track.ts`): "Español latino
  (traducción automática)" with its percentage while it is being made, filled from
  `/lines?since=<seq>` when the job's websocket events say there is something newer; a
  Spanish-first profile without a real Spanish track switches to it once it has translated lines
  near the position, unless a track was picked by hand. Tests in
  `native-player-translation.test.ts` and `player-track.test.ts`. See
  `../../docs/features/subtitle-translation.md`.

## 2026-12 (with the video converter, #376)

- **Converted and direct browser streams are told the translation too** (`start_stream.go`): the
  `PlaybackTypeBrowser` branch calls `announceSubtitleTranslation` after a successful start, both
  when the browser plays the file as it is (after the relay took it) and when it plays the
  server's converted stream (after the player got the session's playlist); only the starting
  client, cancelled with the stream. Tests in `browser_translation_test.go`.
- **The "OCR track ready" work is the device's ready work** (`subtranslate/module.go`): it goes
  through the same per-device tracker, so the device's next stream or its leaving the player
  cancels it. The event loop takes its translation-state call from `Module.streamStatus` (tests
  replace it). Test in `ocr_ready_work_test.go`.
- **The file a direct play or a relayed stream plays is recorded too** (`start_stream.go`,
  `started_release.go`): the link start (the TV's direct play) and the relayed stream record their
  release and file like a browser start, so `GET /playback/ocr` without a session lists that
  file's OCR tracks. Tests in `browser_translation_test.go`.
- **`/status` says the server converts** (`internal/modules/system/webapi/status.go`):
  `capabilities.serverConversion` (always true in this build, in the restricted status too), so
  clients don't probe a playback route. Test in `status_version_test.go`.
