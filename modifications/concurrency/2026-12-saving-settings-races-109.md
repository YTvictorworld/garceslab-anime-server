# Data races when the settings are saved (#109)

Date: 2026-12
Files: `internal/library/autoscanner/autoscanner.go`, `internal/library/autodownloader/autodownloader.go`, `internal/library/autodownloader/autodownloader_torrent.go`, `internal/discordrpc/presence/presence.go`, `internal/torrentstream/playback.go`, `internal/host/settings_characterization_test.go`, `docs/development/testing.md`

## 2026-12 (data races when the settings are saved, #109)

Saving the settings hands the new values to several modules while their goroutines read the
old ones. Four of them did it without synchronisation:

- **Auto scanner** (`internal/library/autoscanner/autoscanner.go`): the goroutine started by
  `Start` read `enabled`, and a scan read the matching settings, without the lock that
  `SetSettings` writes them under. Both now read through the lock. Test:
  `settings_race_test.go`.
- **Auto-downloader** (`internal/library/autodownloader/autodownloader.go`,
  `autodownloader_torrent.go`): its loop and a run read the settings pointer without the lock.
  They now read it through the lock (`IsEnabled`, `currentSettings`); `SetSettings` and `Run`
  release the lock before sending on the loop's channels, so a save can never wait on a loop
  that is waiting for the lock. Test: `settings_race_test.go`.
- **Discord presence** (`internal/discordrpc/presence/presence.go`): `SetSettings` switched off
  two retired options by writing into the settings value it was given, which is the shared
  settings that the API answer and the `settings` event read at the same time. It now keeps its
  own copy and leaves the caller's value alone. Test: `settings_test.go`.
- **Torrent streaming** (`internal/torrentstream/playback.go`): the media player listener read
  the subscriber field that the next settings save replaces. Each listener now gets its own
  subscriber as an argument. Test: `playback_test.go`.

The startup and settings characterization tests (`internal/host`) no longer tolerate these
races: the `knownRaces` list is gone and any race fails them. See
[docs/development/testing.md](../../docs/development/testing.md).
