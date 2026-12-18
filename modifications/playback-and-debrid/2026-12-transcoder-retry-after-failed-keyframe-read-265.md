# Retrying right after a failed keyframe read reads the file again (#265)

Date: 2026-12
Files: `internal/modules/playback/infrastructure/transcoder/cassette/keyframe.go`, `internal/modules/playback/infrastructure/transcoder/cassette/ffprobe_failure_test.go`, `docs/development/testing.md`

## 2026-12 (failed keyframe index forgotten before the waiters wake, #265)

- **The failed index is removed from the cache first** (`cassette/keyframe.go`,
  `getOrExtractKeyframes`): when ffprobe could not read a file's keyframes, the transcoder woke
  the waiting requests with the error and only then removed the failed index from its cache, so
  a request asking again right away could still find it and fail with the same error instead of
  reading the file again. The index is now removed before the waiters are woken.
- **Tests:** `TestRetryRightAfterAFailedKeyframeReadReadsAgain` in `ffprobe_failure_test.go`
  (fails before the fix); `TestFfprobeFailingMidFileIsRetriedNotSavedAsComplete`, which failed
  in CI because of it, passes 1000 runs on one CPU. See
  [testing](../../docs/development/testing.md).
