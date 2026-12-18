# The transcoder no longer races on segment requests, reuses half-written segments or saves a cut-off file's keyframes as complete (#254, #255, #258)

Date: 2026-12
Files: `internal/modules/playback/infrastructure/transcoder/cassette/pipeline.go`, `internal/modules/playback/infrastructure/transcoder/cassette/session.go`, `internal/modules/playback/infrastructure/transcoder/cassette/settings.go`, `internal/modules/playback/infrastructure/transcoder/cassette/tracker.go`, `internal/modules/playback/infrastructure/transcoder/cassette/keyframe.go`, `internal/modules/playback/infrastructure/transcoder/videofile/info.go`, `internal/modules/playback/infrastructure/transcoder/cassette/segment_race_test.go`, `internal/modules/playback/infrastructure/transcoder/cassette/partial_segment_test.go`, `internal/modules/playback/infrastructure/transcoder/cassette/stuck_stop_test.go`, `internal/modules/playback/infrastructure/transcoder/cassette/head_slot_test.go`, `internal/modules/playback/infrastructure/transcoder/cassette/segment.go`, `internal/modules/playback/infrastructure/transcoder/cassette/ffprobe_truncated_test.go`, `docs/development/testing.md`

## 2026-12 (two segment requests at the same time, #254)

- **Segment requests of the same encoder no longer race** (`cassette/pipeline.go`): Seanime's
  transcoder replaced an encoder's stop channel on every segment request, without a lock, while
  other requests of the same encoder read it (a data race), and a request that replaced it left
  the requests already waiting with a channel no stop would close. The channel is now guarded by
  the encoder's lock and replaced only after a stop closed it. Test
  `TestSegmentRequestsAtTheSameTimeDoNotRace` (`cassette/segment_race_test.go`).

## 2026-12 (half-written segments, #255)

- **A segment a stopped ffmpeg left half-written is never served** (`cassette/pipeline.go`,
  `cassette/segment.go`, `cassette/session.go`, `cassette/settings.go`, `cassette/tracker.go`, `cassette/cassette.go`):
  ffmpeg writes each segment straight to its final name, and Seanime's transcoder took every
  segment file it found on disk as ready when it made a new encoder for a file. When an encoder
  was stopped in the middle of a segment (switching files, the idle cleaner), the next one served
  the cut file. Now a new encoder reuses only the segments an ffmpeg reported as finished (a
  record kept by the session), never a file just because it is on disk; each encoder writes to
  file names of its own (its session's random id and a generation number in the name), so one still stopping can neither be
  reused half-written nor delete a newer one's files; and once ffmpeg has exited, the files it
  didn't finish are removed to free the disk. A segment ffmpeg lists after it was told to quit
  (it closes the one it is writing early) is not trusted either. An encoder that never got its
  ffmpeg running (stopped by a seek while starting, or ffmpeg could not start) no longer keeps its
  range marked as being encoded, which made going back to those segments fail after 30 s. A new encoder of the same quality or audio track
  waits for the stopped one to exit only to avoid two encoders at once: with the request's
  limit, at most 5 s from when the new encoder was made (one deadline shared by all requests, so a
  player that retries with short timeouts gets the quality back), and other qualities and tracks
  don't wait. Reaping a killed ffmpeg no
  longer waits for a child still holding its output (5 s at most). Stopping a session tells all
  its encoders to stop before waiting for any, and the idle cleaner and a transcoder restart no
  longer wait behind one stuck ffmpeg (a restart waits at most 10 s per session, all at once).
  Tests in
  `cassette/partial_segment_test.go` and `cassette/stuck_stop_test.go`.

## 2026-12 (cut-off files, #258)

- **A cut-off file's keyframes are not saved as complete** (`cassette/keyframe.go`,
  `cassette/session.go`): on a cut-off file ffprobe prints the keyframes it could read, reports
  "File ended prematurely" and exits 0, so Seanime's transcoder marked the partial index complete
  and saved it (the episode ended early for good, even once the download had finished). A read
  that reported an error and stops more than 30 s before the file's duration is still served to
  the session (the file plays as far as it goes, as before), but it is never saved: it is kept in
  memory only, and read again when the file's size or modification time changed (a download that
  went on) or after a transcoder restart.
  A cut-off file where ffprobe read only one keyframe still gets 2 s keyframes made from its
  duration, as before.
- **The duration ffprobe of the one-keyframe fallback can be stopped** (`cassette/keyframe.go`,
  `videofile/info.go`): it ran without the transcoder's context, so a restart didn't stop a hung
  one. `FfprobeGetInfoContext` takes a context; the fallback uses the extraction's.
- **A keyframe read stopped by a restart is logged at debug level**, not as an error
  (`cassette/keyframe.go`). Tests in `cassette/ffprobe_truncated_test.go`.
