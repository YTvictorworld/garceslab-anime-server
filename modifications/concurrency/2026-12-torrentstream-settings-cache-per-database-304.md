# Each database caches its own torrent streaming settings (#304)

Date: 2026-12
Files: `internal/database/db/db.go`, `internal/database/db/settings.go`, `docs/architecture/overview.md`, `docs/development/testing.md`

## 2026-12 (torrent streaming settings cache, #304)

- **The torrent streaming settings cache** (`internal/database/db/settings.go`, `db.go`): Seanime
  cached them in the package variable `CurrTorrentstreamSettings` (under a lock since #205),
  shared by every `Database` in the process. The server opens one database, so people saw no
  difference, but tests reset the variable between runs: a settings call from a plugin still
  saving when its test gave up raced with that reset, and a database could see the settings
  another one saved. Each `Database` now has its own store for them, like the transcoding
  settings (S-15 (d)); nothing in the server reset it. See `docs/development/testing.md` ("Tests
  that failed only on a loaded machine"); test `TestTorrentstreamSettingsCacheBelongsToItsDatabase`
  in `database/db/player_settings_race_test.go`.
