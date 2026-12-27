# Subtitles of older ASS tracks show again, and the player starts on the full dialogue

Date: 2026-12
Files: `internal/shared/assfmt/`, `internal/modules/subtranslate/application/`, `internal/modules/playback/infrastructure/matroska/mkvparser.go`, `internal/modules/subtranslate/infrastructure/extract/`, `internal/modules/subtranslate/domain/output.go`, `seanime-web/src/app/(main)/_features/video-core/video-core-subtitles.ts`, `seanime-web/src/app/(main)/_features/video-core/video-core-subtitle-pick.ts`, `docs/features/browser-playback.md`, `docs/features/subtitle-translation.md`

## 2026-12 (ASS tracks with a short Format, the starting subtitle track)

- **ASS/SSA lines split by the track's own [Events] Format** (Seanime's `mkvparser.go`
  `processSubtitleData`; new `internal/shared/assfmt`): Seanime assumed the standard nine fields
  and dropped every line with fewer (`len(values) < 9`), so a track with
  `Format: Layer, Start, End, Style, Text` showed no subtitles at all. The line is now split by the
  track header's Format (the text keeps its commas, a shorter line keeps its text, a trailing NUL
  goes); the event's extraData now also has `readorder`. The subtitle translation's extraction
  uses the same split (it translated the raw fields as text), and its ASS output writes the
  standard Format line for its standard Dialogue lines. Tests in `assfmt_test.go`,
  `matroska/ass_short_format_test.go`, `extract/ebml_test.go`, `domain/output_test.go`; the
  parser's characterization golden gains `readorder`.
- **The player's starting subtitle track** (Seanime's `video-core-subtitles.ts`
  `getDefaultSubtitleTrackNumber`, now `video-core-subtitle-pick.ts`): within a preferred language
  a forced (signs) track was taken first; it is now the last choice, and without a preferred
  language a forced track or a random first track is never picked. The ASS event's margins and
  read order are read from the server's lower-case keys (`marginl`, `readorder`; Seanime read
  camelCase and always fell back). Tests in `video-core-subtitle-pick.test.ts`. See
  `docs/features/browser-playback.md`.
- **Translations made before the fix are made again** (`subtranslate/application/stale_ass.go`,
  `enqueue.go`): a finished job of such a track kept its raw-field text; when its file plays again
  and most of its saved source lines still start with the raw fields (`1,0,Default,`), it is
  deleted and translated anew. Tests in `stale_ass_test.go` and
  `service_test.go` (`TestStaleASSTranslationIsMadeAgain`).
