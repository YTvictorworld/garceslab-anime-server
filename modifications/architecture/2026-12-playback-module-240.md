# The debrid stream start and the players move into the playback module (#240)

Date: 2026-12
Files: `internal/modules/playback/`, `internal/debrid/client/` (moved), `internal/directstream/` (moved), `internal/videocore/` (moved), `internal/mediacore/` (moved), `internal/nativeplayer/` (moved), `internal/mkvparser/` (moved), `internal/player/types.go`, `internal/player/ports.go`, `internal/handlers/playback_manager.go` (moved), `internal/handlers/profiles_viewers.go`, `internal/handlers/debrid.go`, `internal/handlers/directstream.go`, `internal/handlers/videocore.go`, `internal/handlers/routes.go`, `internal/core/app.go`, `internal/core/config.go`, `internal/core/modules.go`, `internal/core/profiles.go`, `internal/host/`, `internal/plugin/app_context.go`, `internal/plugin/debrid.go`, `internal/plugin/videocore.go`, `internal/playlist/manager.go`, `internal/torrentstream/`, `internal/mediastream/repository.go`, `codegen/internal/`, `codegen/generated/`, `seanime-web/src/api/generated/types.ts`, `docs/architecture/overview.md`, `docs/development/testing.md`, `AGENTS.md`

## 2026-12 (refactor steps S-15 (b) and (c), #240)

Nothing changes for people using the TV or the web.

- **The debrid stream start** (Seanime code, `internal/debrid/client`) moved with `git mv` to
  `internal/modules/playback/application/debridstream`. Its types and the `Streams`,
  `DebridTorrents` and `DebridClient` interfaces are the module's contract
  (`internal/modules/playback/contracts`, generated names `DebridClient_…` unchanged); core, the
  handlers, plugins and the playlist use the contract, and `internal/host` builds the module
  (`core.ConfigOptions.NewPlayback`). Its package variables became per-repository state (the
  track preference hook is `SetTrackPreference`; the download retries, language-wait stall,
  pending files poll and rename seam are `tunables`).
- **The players** (Seanime code, `internal/directstream`, `videocore`, `mediacore`,
  `nativeplayer`, `mkvparser`) moved to the module's `infrastructure/` (`mkvparser` as
  `infrastructure/matroska`). The Matroska types are `contracts/matroska` (`MKVParser_…`
  unchanged). Legacy code uses the players through the player port `internal/player/ports.go`.
  Package variables became constants, functions or fields; the subtitle tag patterns became
  `stripDelimited` (tested against the old regular expressions).
- **The desktop mpv core target** (`player.TargetMpvCore`, `directstream.PlaybackTargetMpvCore`)
  is removed: the mpv core is parked. The generated `Player_Target` type is `"videocore"` only.
- **The per-device manual tracking** (`/playback-manager/manual-tracking/{start,cancel}`,
  `/playback-manager/sync-current-progress`) moved from `internal/handlers` to the module's
  `application/manualtracking` and `webapi/playback_manager.go`.
- Locked by characterization golden files recorded on `main` first: the viewer sessions through
  the routes, the mediastream routes, the native player events, plus the stream start, Range
  serving, video core, Matroska and playlist goldens of #235. See
  `../../internal/modules/playback/README.md` and `../../docs/architecture/overview.md`.
