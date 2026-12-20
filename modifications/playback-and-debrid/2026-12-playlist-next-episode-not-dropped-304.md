# A playlist moves on to the next episode even when the episode ends while it is still loading (#304)

Date: 2026-12
Files: `internal/modules/playback/application/playlist/manager.go`, `docs/development/testing.md`

## 2026-12 (playlist next episode under load, #304)

- **Playing the next episode** (`internal/modules/playback/application/playlist/manager.go`):
  Seanime's `playNextEpisode` returned at once when another call was still loading an episode
  (the `isLoadingNextEpisode` flag, checked and set in two steps), so when the player reported the
  end of an episode before the load of that same episode had finished (the start of a playlist on
  a busy server), the request was dropped and the playlist stayed on the episode that ended.
  `playNextEpisodeAfter(ended)` now waits for the running load and skips only when the playlist
  has already moved past the episode that ended, so the same ending never advances twice. An end
  reported while no episode is current yet (the playlist still starting) moves nothing, so the
  first episode is never skipped (`TestPlaylistManagerEpisodeEndedBeforeAnyEpisodeIsCurrentDoesNotSkipTheFirst`,
  found in the review of #307). See
  `docs/development/testing.md` ("Tests that failed only on a loaded machine"); test
  `TestPlaylistManagerEpisodeEndedWhileItsLoadIsFinishingStillAdvances` in `manager_test.go`.
