# A start waiting for its link answers when a plugin's file check fails (#267)

Date: 2026-12
Files: `internal/modules/playback/application/debridstream/start_stream.go`, `internal/modules/playback/application/debridstream/start_run.go`, `internal/modules/playback/application/debridstream/slots.go`, `internal/modules/playback/application/debridstream/tunables.go`, `internal/modules/playback/contracts/start_failed.go`, `docs/features/phase2-direct-play.md`

## 2026-12 (awaited start always answers, #267)

- **Awaited start** (`start_stream.go`): a debrid start with the playback type `noneAndAwait`
  (the request answers only when the link is ready) waited for a signal that each way out of
  the link step had to send by hand. Two didn't: a plugin that asked to check the stream file
  (`OnDebridSkipStreamCheck` with its default prevented) and the check failing, or the stream
  being cancelled during the check. A plugin that changed the playback type in
  `OnDebridSendStreamToMediaPlayer` left it waiting too. The request then never answered. The
  link step now sends the signal when it ends, whichever way, and the answer comes from the
  start's state machine (`startRun.failure` in `start_run.go`): a failed start answers with its
  reason (also when the link never came, which answered OK before), a cancelled or replaced
  one answers OK as before. The viewer session (by its id, #256) or the relayed lane (#250) is
  freed once, by the link step, as for any failed start. A failed link step sends one
  `DirectStreamFailed`; a panic in the link step sends none (the recovered start only calls the
  start-failed hook), which `TestPanicInTheLinkStepAnswersAnAwaitedStartWithAFailure` checks
  (#272).
- **Waits that a cancel ends** (`start_stream.go`, `slots.go`): the 150 ms pause after adding
  the release and the wait between a plugin's file checks (8 s by default, the plugin's
  `RetryDelay`) were plain sleeps, so a start cancelled or replaced meanwhile only stopped once
  they ran out. They now end at once when the start's slot is stopped (`streamSlot.done`) or
  its link step is cancelled; the start then stops as cancelled, as it did after the wait.
- **Tests:** `TestAwaitedStartAnswersWhenThePluginsFileCheckFails`,
  `TestAwaitedStartAnswersWhenCancelledDuringThePluginsFileCheck`,
  `TestAwaitedStartAnswersOnEveryWayOut`, `TestPauseAfterAddingEndsWhenTheStartIsCancelled`,
  `TestWaitBetweenFileChecksEndsWhenTheStartIsCancelled` (`start_await_test.go`); they hang
  (or answer OK for the missing link) without the fix. They follow the start by channels and
  hooks only (the recorded events' `onSend` hook in `stream_sessions_test.go`), never by
  polling. See
  [phase 2 direct play](../../docs/features/phase2-direct-play.md).
