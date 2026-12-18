# The transcoder answers when ffprobe fails, and a settings save always applies (#244, #246, #247)

Date: 2026-12
Files: `internal/modules/playback/infrastructure/transcoder/cassette/keyframe.go`, `internal/modules/playback/infrastructure/transcoder/cassette/session.go`, `internal/modules/playback/infrastructure/transcoder/cassette/keyframe_test.go`, `docs/development/testing.md`

## 2026-12 (#244)

- **A transcoded local file no longer waits forever when ffprobe can't run**
  (`cassette/keyframe.go`, `cassette/session.go`): Seanime's transcoder read a file's keyframes
  with ffprobe in a goroutine and made the requests wait for the first ones. When ffprobe couldn't
  start (a wrong path in the settings, or missing), or read no keyframe and the duration fallback
  failed too, nothing woke the requests, and the stuck index stayed cached, so every later request
  for the file waited too. Now the requests get the error, the failed index is forgotten (the next
  request tries again), ffprobe is reaped, and the keyframes file is written from a copy taken
  under the index's lock (the old copy raced with the waiting requests). See
  `docs/development/testing.md`; tests in `cassette/keyframe_test.go`.
