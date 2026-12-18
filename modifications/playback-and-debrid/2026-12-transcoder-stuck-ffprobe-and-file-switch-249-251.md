# The transcoder gives up on a stuck ffprobe, and going back to a file works again (#249, #251)

Date: 2026-12
Files: `internal/modules/playback/infrastructure/transcoder/cassette/keyframe.go`, `internal/modules/playback/infrastructure/transcoder/cassette/cassette.go`, `internal/modules/playback/infrastructure/transcoder/cassette/session.go`, `internal/modules/playback/infrastructure/transcoder/cassette/tracker.go`, `internal/modules/playback/infrastructure/transcoder/transcode.go`, `internal/modules/playback/infrastructure/transcoder/cassette/ffprobe_failure_test.go`, `internal/modules/playback/infrastructure/transcoder/cassette/file_switch_test.go`, `internal/modules/playback/infrastructure/transcoder/cassette/destroy_test.go`, `internal/modules/playback/infrastructure/transcoder/cassette/keyframe_test.go`, `docs/development/testing.md`

## 2026-12 (a stuck or failing ffprobe, #251)

- **A stuck ffprobe no longer makes local playback wait forever** (`cassette/keyframe.go`,
  `cassette/cassette.go`, `cassette/session.go`, `transcode.go`): Seanime's transcoder read a
  file's keyframes with an ffprobe that had no context and no timeout, and the player's requests
  waited for it without watching their own context. When ffprobe hung (a network drive that
  stopped answering), every request waited forever, even after the player left, and restarting
  the transcoder didn't stop that ffprobe. Now ffprobe is killed when the transcoder is destroyed
  or when it prints nothing for two minutes, and a request stops waiting when the player goes
  away (the master and variant playlist requests now take the request's context).
- **A failed keyframe read is never kept as complete** (`cassette/keyframe.go`): ffprobe's exit
  error was discarded, so when it died mid-file the keyframes read so far were marked complete and
  saved to `keyframes.json` (the episode ended early). When it failed after the first keyframes,
  the index stayed cached incomplete and the player got a playlist that never grew. Now the error
  is returned, nothing is saved, the index is forgotten, and the session answers the error and is
  dropped, so the next request starts over. See `docs/development/testing.md`; tests in
  `cassette/ffprobe_failure_test.go`.

## 2026-12 (going back to a file, #249)

- **Going back to a file you switched away from plays it again** (`cassette/session.go`,
  `cassette/tracker.go`): when a client switched to another file, Seanime's transcoder stopped the
  first file's encoders but kept them in its session for four hours. Coming back to that file
  reused the stopped encoders, and every segment not encoded yet failed until the session was
  destroyed. Stopping a session now also drops its encoders, so the next request starts new ones
  (they reuse the segments already on disk), and the encoders are stopped after the session's
  locks are released (stopping one waits for ffmpeg to exit). Test
  `TestGoingBackToAFileServesItsSegmentsAgain` (`cassette/file_switch_test.go`).
