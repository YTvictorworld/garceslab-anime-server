# A start whose viewing session ended says so, and a late replaced start keeps the newer start's options (#263)

Date: 2026-12
Files: `internal/modules/playback/contracts/viewer_session.go`, `internal/modules/playback/application/viewersessions/viewersessions.go`, `internal/modules/playback/application/debridstream/slots.go`, `internal/modules/playback/application/debridstream/start_stream.go`, `docs/features/phase2-direct-play.md`

## 2026-12 (session ended while a start waited, previous options, #263)

- **Session ended, not replaced** (`playback.ErrStartSessionEnded`,
  `application/viewersessions/viewersessions.go`): a direct start whose device's viewer session
  ended for another reason while it waited (idle, disconnected past the grace, stopped from
  Settings, the profile watching on another device, the profile deleted) answered
  `STREAM_START_SUPERSEDED: a newer start on this device replaced this one`, which was not
  true. The session check now tells the two apart (the device has another session: superseded;
  it has none: `STREAM_START_SESSION_ENDED`), before the stream start and again under the
  streams' lock. Both still stop without taking a stream and are answered with status 500 like
  before.
- **Previous stream options** (`application/debridstream/slots.go`, `start_stream.go`): the
  start wrote its options as the previous stream options (what a plugin reads back) before
  checking that it was still current, so a replaced start arriving late overwrote the newer
  start's. They are now recorded under the streams' lock, only once the start took its stream.
- **Tests:** `TestDirectStartWhoseSessionEndedWhileWaitingSaysSo` (`internal/handlers`),
  `TestSupersededStartKeepsTheNewerStartsPreviousOptions` and
  `TestDirectStartWhoseSessionEndedSaysSo` (`application/debridstream`); the first two fail
  before the fix. See [phase 2 direct play](../../docs/features/phase2-direct-play.md).
