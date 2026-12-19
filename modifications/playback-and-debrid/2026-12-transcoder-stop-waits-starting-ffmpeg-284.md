# A transcoding request never hangs after a stop that came while ffmpeg was starting (#284)

Date: 2026-12
Files: `internal/modules/playback/infrastructure/transcoder/cassette/pipeline.go`, `docs/development/testing.md`

## 2026-12 (a stop while ffmpeg starts, #284)

- **The bug**: a transcoding head was counted in the pipeline's wait group only once its ffmpeg
  was registered. A stop (a file switch, a viewer leaving) that came while the ffmpeg was
  starting said the pipeline had stopped at once, while that ffmpeg still ran and held its slot
  of the governor (as many slots as CPUs). The next pipeline of that quality stopped waiting for
  it, and with every slot taken its request waited for a slot without end, past its own
  deadline: the governor wait used the pipeline's context, not the request's. Seen as a hang of
  `TestStuckEncoderStopBlocksOnlyItsOwnPipeline` on CI (4 CPUs).
- **Fix** (`pipeline.go`, `runHead`): the head counts in `activeHeadsWg` from when it takes its
  slot in the pipeline (under `headsMu`, only while the pipeline isn't stopped), so the stop
  waits until every ffmpeg it started has exited; the governor wait ends with the request or
  the pipeline, whichever is first.
- **Tests** (`stop_waits_starting_ffmpeg_test.go`, both fail before the fix):
  `TestStopWaitsForAnFfmpegStillStarting` stops the pipeline between ffmpeg's start and its
  registration; `TestSegmentRequestWaitingForAGovernorSlotEndsWithItsContext` takes every
  governor slot and expects a 200 ms request to return. See `docs/development/testing.md`.
