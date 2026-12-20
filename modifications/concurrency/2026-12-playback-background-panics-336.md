# A panic in a background goroutine of playback no longer takes down the server (#336)

Date: 2026-12
Files: `internal/modules/playback/infrastructure/transcoder/cassette/`, `internal/modules/playback/infrastructure/directstream/`, `internal/modules/playback/infrastructure/mediacore/mediacore.go`, `internal/modules/playback/infrastructure/videocore/videocore.go`, `internal/modules/playback/application/playlist/manager.go`, `internal/modules/playback/application/debridstream/download.go`, `docs/development/testing.md`

## 2026-12 (#336)

- **Background goroutines of playback recover from a panic and fail cleanly**: in Seanime, a
  panic in any goroutine the playback code started (not the HTTP handler's own, which `net/http`
  recovers) ended the whole server. Now they recover and leave their operation in a clean failed
  state. Transcoder (`cassette/session.go`, `keyframe.go`, `pipeline.go`, `tracker.go`,
  `cassette.go`): the segment worker answers the error through its channel, a failed keyframe
  extraction or session start wakes its waiters with an error and is forgotten, an encoder head
  gives back its governor slot and its place and stops its ffmpeg, the segment-list reader and the
  reaper still reap ffmpeg and wake the waiting requests, the client tracker goes on; finished or
  failed keyframe indexes drop their listeners. Direct stream (`stream.go`, `subtitles.go`,
  `torrentstream.go`, `debridstream.go`, `urlstream.go`): a stream whose load panics fails like a
  load error, the player event loop handles each event on its own and releases the playback lock,
  a panicking subtitle event stops only its subtitle stream. Media core and video core: their
  loops and event callbacks recover per event, and the media core updates its session under a
  deferred unlock. Playlist: the playlist stops with an error toast. Debrid downloads: the
  download fails, its caller hears it once, and it can be started again. Tests:
  `panic_recovery_test.go` in each of those packages (test hooks as struct fields, nil in
  production; `internal/testutil/leakcheck`). See `../../docs/development/testing.md`.
- **Review fixes** (#336): a panic must never leave a lock held or a waiter asleep. Video core
  (`videocore.go`): a status event with `"payload": null` dereferenced the nil payload while the
  status lock was held and unlocked by hand, so the recovery left the lock held and the player
  froze; status updates now unlock by defer and work on a copy of the status (its readers hold the
  pointer), every decoded payload is checked for nil, and sending to a subscriber and closing it are
  exclusive (the dispatcher could send on a channel `Unsubscribe` was closing). Direct stream
  (`stream.go`): the stream load takes the playback lock through a helper that remembers it holds
  it, so the recovery releases it before failing the start (it isn't reentrant). Playlist
  (`manager.go`): a recovered panic stops its playlist only if it is still the current one, checked
  with the stop under the manager lock, and a replaced playlist's goroutine no longer resets the
  newer playlist's state and subscription. Transcoder (`keyframe.go`): a panic right after reading
  cached keyframes still releases the waiters. Tests: `TestNullStatusPayloadDoesNotJamThePlayer`,
  `TestPanicInsideAStatusUpdateReleasesTheLock`, `TestPanicInTheDispatcherKeepsItRunning`,
  `TestUnsubscribeWhileTheDispatcherSendsDoesNotRace`,
  `TestPanicWhileLoadingAStreamHoldsTheLockFailsTheStart`,
  `TestPanicOfAnOldPlaylistDoesNotStopANewerOne`, `TestPanicAfterReadingCachedKeyframesStillAnswers`.
