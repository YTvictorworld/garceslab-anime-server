# A start whose viewing session ended says so, and a late replaced start keeps the newer start's options (#263)

Date: 2026-12
Files: `internal/modules/playback/contracts/viewer_session.go`, `internal/modules/playback/application/viewersessions/viewersessions.go`, `internal/modules/playback/application/debridstream/slots.go`, `internal/modules/playback/application/debridstream/start_stream.go`, `docs/features/phase2-direct-play.md`, `internal/modules/playback/application/manualtracking/manualtracking.go`, `internal/modules/playback/application/debridstream/cancel_stream.go`, `internal/modules/playback/application/debridstream/browser_start.go`, `internal/modules/playback/contracts/streams.go`, `internal/modules/profiles/application/sessions/sessions.go`, `seanime-web/src/app/(main)/entry/_containers/debrid-stream/debrid-stream-overlay.tsx`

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

## 2026-12 (review of #376: a late tracking cancel)

- **A late manual-tracking cancel no longer stops a newer start** (`manualtracking.go`): the TV
  started the same episode again (handing it to the server) and cancelled its previous tracking a
  moment later; the cancel matched the new start's session by episode and stopped that start. The
  tracking remembers the session each device last tracked; a cancel of that episode when a newer
  start has replaced that session (not tracking yet) is ignored. Leaving the player while a start
  loads still frees its slot. Tests in `internal/host/profiles_late_tracking_cancel_test.go`.
- **A start stopped by its own device's "stopped" is told** (`viewersessions.go`
  `OnSessionEnded`, `debridstream/cancel_stream.go`, `contracts/streams.go`
  `CancelStreamOptions.NotifyStartStopped`, server only): the other reasons send
  `viewer-session-ended`; "stopped" sent nothing, so a start it cancelled before its link came now
  sends its client a failed stream state with `STREAM_START_SESSION_ENDED` and closes its player.
  Tests `start_stopped_test.go`, `TestAStoppedSessionAsksItsStartToBeTold`.
- **Final review of #376**: a cancel is taken as late only when the current session replaced
  exactly the tracked one (`ViewerSession.ReplacedID`, server only, set by the registry): after
  the tracked session ended another way (idle, disconnected, stopped from Settings) and the device
  started again, leaving while it loads frees the slot (test
  `TestAfterTheTrackedSessionEndedLeavingWhileLoadingFreesTheSlot`). A start the device stopped
  itself closes its browser player quietly (no failed state, no "Start it again" toast); the
  built-in player is left alone (its abort would end the relayed stream). Test
  `TestAStartStoppedByItsSessionClosesItsPlayerQuietly`.
- **Review of b19a6708f**: `ReplacedID` carries the tracked session through restarts that never
  played (A tracked → B → C: a late cancel of A leaves C alone; test
  `TestALateTrackingCancelAfterTwoRestartsDoesNotStopTheNewest`). A start stopped by its own
  device's "stopped" sends that device `debrid-stream-state` `status: "stopped"` (new, not an
  error; the web's overlay drops its loading state), also for the TV's link start, which had no
  word before (test `TestALinkStartStoppedByItsSessionGetsTheStoppedState`).
