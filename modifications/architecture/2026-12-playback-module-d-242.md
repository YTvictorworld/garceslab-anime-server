# The viewer sessions' stream start, the playlist, the transcoder and the stream routes move into the playback module (#242)

Date: 2026-12
Files: `internal/modules/playback/`, `internal/playlist/` (moved), `internal/mediastream/` (moved; its unused `transcoder/` removed), `internal/handlers/debrid.go`, `internal/handlers/directstream.go` (moved), `internal/handlers/profiles_viewers.go`, `internal/handlers/profiles_hooks.go`, `internal/handlers/routes.go`, `internal/handlers/mediastream.go`, `internal/core/app.go`, `internal/core/config.go`, `internal/core/modules.go`, `internal/core/profiles.go`, `internal/database/db/db.go`, `internal/database/db/settings.go`, `internal/database/models/mediastream_settings.go`, `internal/shared/settings/store.go`, `internal/player/ports.go`, `internal/plugin/app_context.go`, `internal/host/`, `mobile/mobile_test.go`, `codegen/internal/`, `codegen/generated/`, `seanime-web/src/api/generated/`, `docs/`, `AGENTS.md`

## 2026-12 (refactor step S-15 (d), #242; bug #243)

Nothing changes for people using the TV or the web.

- **The viewer sessions' side of a debrid stream start** (Garceslab Anime code: the slot a direct
  stream takes, the lane a relayed one takes, freeing the slot when the start fails, and the glue
  between the sessions registry, the lane and the debrid streams) moved from
  `internal/handlers/debrid.go` and `internal/core/profiles.go` to
  `internal/modules/playback/application/viewersessions`. The stream start and cancel routes moved
  to the module's `webapi/debrid.go` (same file name, so the web's `DEBRID` group keeps them;
  codegen allows this split).
- **The playlist manager** (Seanime code, `internal/playlist`) moved with `git mv` to
  `application/playlist`; core starts it through the module.
- **The transcoder** (Seanime code, `internal/mediastream` with `cassette` and `videofile`) moved
  with `git mv` to `infrastructure/transcoder`, behind the `Transcoder` port
  (`internal/player/ports.go`). Its media container and media information types are the module's
  contracts (`contracts/mediastream`, `contracts/videofile`; generated names unchanged). Its
  package variables became values built in constructors. The unused old
  `internal/mediastream/transcoder` package (replaced upstream by `cassette`) was removed.
- **The transcoding settings cache** (`db.CurrMediastreamSettings`) became a `settings.Store`
  that `internal/host` creates (`core.SettingsStores.Mediastream`), as the debrid settings did in
  S-13; the store gained `CompareAndSwap`. `WithDefaultExecutablePaths` is now a method of
  `models.MediastreamSettings`.
- **The direct stream routes** (`internal/handlers/directstream.go`) moved with `git mv` to the
  module's `webapi/directstream.go`, with the legacy access checks passed in by host.
- **Dead code removed**: `shouldProcessMediaOnServer` (always true since the mpv core was parked)
  and the playlist's `MpvCorePlayer`.
- **Bug fixed** (#243, its own commit): saving the transcoding settings restarted the transcoder
  while the player's requests read it without a lock (a data race). Regression test with `-race`.
- Locked by characterization golden files recorded on `main` first (the transcoder's ladder,
  playlists and hardware profiles; the transcoder's answers; the debrid stream and direct stream
  routes), the existing goldens, and the host and mobile wiring tests. See
  `../../internal/modules/playback/README.md`.
