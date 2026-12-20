# Seeking while a video is still being analysed no longer crashes the transcoder (#332)

Date: 2026-12
Files: `internal/modules/playback/infrastructure/transcoder/cassette/keyframe.go`, `internal/modules/playback/infrastructure/transcoder/cassette/pipeline.go`, `internal/modules/playback/infrastructure/transcoder/cassette/segment.go`, `internal/modules/playback/infrastructure/transcoder/cassette/keyframes_growth_test.go`, `internal/modules/playback/infrastructure/transcoder/cassette/partial_segment_test.go`

## 2026-12 (the segment table follows the keyframes, #332)

- **The segment table misses no keyframe** (`cassette/keyframe.go`, `Follow`; `cassette/pipeline.go`,
  `NewPipeline`): Seanime's transcoder sized a quality's table of segments from the keyframes
  found so far, and only then asked to hear about new ones. Keyframes found in between (the
  read of the file finishing, for example) never reached the table, which stayed shorter than
  the keyframe list for good. A seek then started an encoder past the end of the table, and
  checking its segments panicked ("index out of range [100] with length 100"), taking the
  server down. The table is now sized and subscribed in one step under the keyframe list's
  lock, so it is never shorter than what anyone reads from the list.
- **A segment outside the table is an error, not a crash** (`cassette/segment.go`,
  `cassette/pipeline.go`, `GetSegment`, `runHead`): a request for a segment the playlist never
  listed (a stale or made-up number) panicked the same way. It now gets an error, and every
  read of the table checks its bounds.
- **Tests:** `TestSeekWhileTheKeyframesAreStillArrivingDoesNotCrash` and
  `TestSegmentPastTheKeyframesIsAnErrorNotACrash` in `keyframes_growth_test.go` (both panic
  before the fix). `TestNewPipelineDoesNotReuseAStoppingEncodersUnfinishedSegment` now waits
  until the server read ffmpeg's line for segment 1 before stopping it, like its sibling test
  since #328.
