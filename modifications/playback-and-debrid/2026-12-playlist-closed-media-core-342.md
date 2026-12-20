# A playlist playing no longer pins a CPU core when the server stops (#342)

Date: 2026-12
Files: `internal/modules/playback/application/playlist/manager.go`

## 2026-12 (the media core closes while a playlist plays, #342)

- **The bug**: the media core closes its subscribers' channels when it shuts down. The
  playlist's event goroutine received from its channel in a `select`, without checking that it
  was closed, so it got a zero value at once, again and again: a busy loop at 100% of a CPU core
  that never ended. It showed during the auto-update cleanup, where the process stays alive.
- **Fix** (`manager.go`, the playlist event goroutine): a closed channel stops this playlist
  (only if it is still the current one) and the goroutine stops reading it, so the next turn takes
  `ctx.Done` and cleans up as for any stopped playlist. The other subscribers of the media core
  and the video core (`range` loops, the plugin's `ok` check, the torrent stream's `range`) end
  with the channel and needed no change.
- **Test** (`media_core_closed_test.go`, fails before the fix): closes the media core while a
  playlist plays and expects the event goroutine to end, the playlist to be cleared and no
  goroutine to be left behind.
