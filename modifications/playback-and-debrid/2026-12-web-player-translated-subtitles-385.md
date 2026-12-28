# The web player shows the server's Spanish translation as a subtitle track (#385)

Date: 2026-12
Files: `internal/modules/playback/application/debridstream/`, `internal/events/events.go`, `seanime-web/src/app/(main)/_features/native-player/`, `seanime-web/src/app/(main)/_features/video-core/video-core-subtitles.ts`, `seanime-web/src/lib/subtranslate/`, `seanime-web/src/lib/server/ws-events.ts`, `docs/features/subtitle-translation.md`

## 2026-12 (translated track in the web player, #385)

- **The built-in player is told its file's translation** (`debridstream/stream_events.go`,
  `start_stream.go`): Seanime's built-in player never got anything about the file it played
  besides the "watch" event. After a debrid stream starts in it, the server now sends
  `native-player-subtitle-translation` (media, episode and the translation state; never the link
  or the debrid service) to the client that started it, in the background, bounded at 2 minutes.
  Tests in `native_translation_test.go`.
- **The subtitle manager takes tracks added later without switching to them, and lines that
  replace earlier ones** (`video-core-subtitles.ts`): `addEventTrack(track, { select: false })`
  (Seanime always selected an added track), `upsertSubtitleEvents` (same id: replaced and redrawn),
  `setTrackLabel`, and the styles of every event track, not only the file's.
- **The translated track** (`native-player/native-player-translation.ts`,
  `use-native-player-translation.ts`, `lib/subtranslate/player-track.ts`): "Español latino
  (traducción automática)" with its percentage while it is being made, filled from
  `/lines?since=<seq>` when the job's websocket events say there is something newer; a
  Spanish-first profile without a real Spanish track switches to it once it has translated lines
  near the position, unless a track was picked by hand. Tests in
  `native-player-translation.test.ts` and `player-track.test.ts`. See
  `../../docs/features/subtitle-translation.md`.
