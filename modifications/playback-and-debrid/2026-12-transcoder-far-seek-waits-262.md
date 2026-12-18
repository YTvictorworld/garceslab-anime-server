# After a far seek the transcoder serves the segment on the first request (#262)

Date: 2026-12
Files: `internal/modules/playback/infrastructure/transcoder/cassette/pipeline.go`, `internal/modules/playback/infrastructure/transcoder/cassette/seek_wait_test.go`, `docs/development/testing.md`

## 2026-12 (the seeking request waits for its new encoder, #262)

- **The seeking request waits for its own encoder** (`cassette/pipeline.go`, `killDistantHeads`):
  Seanime's transcoder, when a request jumped far away, stopped the distant encoders by closing
  the stop channel every waiting request shares, including the one the seeking request itself
  had just taken. That request failed at once, before the new encoder could write its segment,
  and the player had to ask again. The stop now makes the next channel under the same lock and
  hands it to the seeking request, which waits for the encoder it starts. Requests already
  waiting on a stopped encoder are still told to stop waiting, as before.
- **A stopped encoder that was still starting frees its range at once** (`killHeadLocked`): its
  slot stayed until its own start noticed the stop, so a seeking request whose segment that
  range covered took it as being encoded and waited 30 s instead of starting an encoder.
- **Tests:** `TestFarSeekRequestWaitsForItsNewHead` and `TestFarSeekPastAStartingHeadStartsItsOwn`
  in `seek_wait_test.go` (both fail before the fix). See
  [testing](../../docs/development/testing.md).
