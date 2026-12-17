# Data race: the first setup changed the shared transcoding and torrent streaming settings (#205)

Date: 2026-12
Files: `internal/handlers/settings.go`, `internal/handlers/getting_started_player_settings.go`, `internal/handlers/mediastream.go`, `internal/database/db/settings.go`, `internal/mediastream/repository.go`, `internal/core/modules.go`, `docs/development/testing.md`

## 2026-12 (data race: the first setup and the transcoding and torrent streaming settings, #205)

The transcoding (mediastream) and torrent streaming settings are cached in two package
variables, and the value `GetMediastreamSettings` / `GetTorrentstreamSettings` return is that
cached value, shared by every reader. Three places raced on it:

- **The first setup** (`internal/handlers/settings.go`, now
  `getting_started_player_settings.go`): when transcoding or torrent streaming was chosen, a
  goroutine set `TranscodeEnabled`, or `Enabled` and `IncludeInLibrary`, on the cached value and
  then saved it, while the modules refresh that the same request runs read it. It now saves a
  changed copy, as #201 did for the debrid settings. Test:
  `getting_started_player_settings_test.go`.
- **The caches themselves** (`internal/database/db/settings.go`): `Upsert…` wrote
  `CurrMediastreamSettings` / `CurrTorrentstreamSettings` and `Get…` read them without a lock.
  Both now go through a lock; the caching rules didn't change (Upsert caches the caller's value, a
  read from the database isn't cached). Test: `player_settings_race_test.go`.
- **The mediastream module** (`internal/mediastream/repository.go`, `internal/core/modules.go`,
  `internal/handlers/mediastream.go`): `InitializeModules` filled in the default ffmpeg and
  ffprobe paths by changing the cached value in place. It now works on a copy
  (`WithDefaultExecutablePaths`); the refresh swaps that copy into the cache when the cache still
  holds the value it read (`ReplaceCachedMediastreamSettings`), and saving the transcoding
  settings answers with it, so readers see the same filled-in paths as before. Test:
  `internal/mediastream/settings_copy_test.go`.

Nothing changes in what is saved or shown. See `docs/development/testing.md` ("Data races").
