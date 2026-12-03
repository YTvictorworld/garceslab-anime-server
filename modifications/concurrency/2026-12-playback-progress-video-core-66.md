# Data races: playback progress and video core (#66)

Date: 2026-12
Files: `internal/library/playbackmanager/progress_tracking.go`

## 2026-12 (data races: playback progress and video core, #66)

- **Playback progress** (`internal/library/playbackmanager/progress_tracking.go`): when an
  episode or stream finished, `handleVideoCompleted` and `handleStreamingVideoCompleted` notified
  the playback subscribers from a goroutine that read the playback state while
  `autoSyncCurrentProgress` set its `ProgressUpdated` flag (`go test -race` data race). Subscribers
  (playlists, plugins) could get either value. The goroutine now gets a copy of the state taken
  before the AniList sync, so the "status changed" event on completion always carries the state
  from before the sync; the client still learns of the update from the "progress updated" and
  "video completed" events. Covered by `TestPlaybackManagerUnitLocalPlaybackStatusAndProgressTracking`
  and `TestPlaybackManagerUnitStreamPlaybackStatusAndProgressTracking`.
- **Tests only:** `TestPlaybackManagerLiveRepositoryStreamCompletionSyncsProgress` read the history
  map while the repository goroutine was still writing it (the AniList call it waited for happens
  before that write); it now waits for the entry under the event lock. The video core tests'
  recording WebSocket manager keeps the sent events under a mutex, because `GetSkipData` and the
  player state requests send from a goroutine while the test polls them. `go test -race -count=20`
  passes for `videocore`, `playbackmanager`, `playlist` and `nativeplayer`.
