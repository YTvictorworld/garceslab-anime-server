# A failed direct start no longer ends a newer start on the same TV (#256)

Date: 2026-12
Files: `internal/modules/playback/contracts/viewer_session.go`, `internal/modules/playback/contracts/streams.go`, `internal/modules/playback/application/viewersessions/viewersessions.go`, `internal/modules/playback/application/debridstream/slots.go`, `internal/modules/playback/application/debridstream/cancel_stream.go`, `internal/modules/playback/application/debridstream/repository.go`, `internal/modules/playback/application/debridstream/start_stream.go`, `docs/features/phase2-direct-play.md`

## 2026-12 (failed direct start keeps the newer start, #256)

- **Release by session id** (`application/viewersessions/viewersessions.go`): a failed direct
  start released the device's viewer session by client, anime and episode, so when the same TV
  started the same episode twice and the older start failed after the newer one succeeded, it
  ended the newer start's session ("Now watching" lost it, its slot was free for others). A
  failed start now releases the session it took, by its id (`ReleaseByID`).
- **A stream belongs to its session** (`playback.WithViewerSession`, the stream slot's
  `sessionId` in `application/debridstream/slots.go`): the direct stream records the session
  its start took. A session's end cancels only that stream (`CancelDirectStreamOf`, used by
  `OnSessionEnded`), never a newer start's link resolution, and the stream's late "failed"
  event ends only its own session. A direct stream started without a session (a plugin's start
  on that device) is still cancelled when the device's session ends, as before.
- **A replaced start stops** (`playback.ErrStartSuperseded`, review of #260): a start that
  waited (for example for the release's magnet link) while a newer start of the same device took
  a new session no longer goes on with its old session: the viewer sessions check that its
  session is still the device's before the stream start, and the stream start checks it again,
  under its lock, when it takes the device's stream. Otherwise the old start took the newer
  start's stream and, when it failed, left the newer session in "Now watching" with no stream.
- **Tests:** `TestFailedOlderDirectStartKeepsTheNewerStart` (fails before the fix),
  `TestSupersededDirectStartLeavesTheNewerStartAlone` (`internal/handlers`, fails before the
  fix), `TestSupersededDirectStartDoesNotTakeTheStream`, `TestSessionEndCancelsADirectStreamWithoutSession`,
  `TestFailedDirectStartFreesItsSession`, `TestLateFailureOfAnOlderDirectStreamKeepsTheNewerSession`
  (`application/viewersessions`), `TestDirectStreamBelongsToItsViewerSession`
  (`application/debridstream`). See
  [phase 2 direct play](../../docs/features/phase2-direct-play.md).
