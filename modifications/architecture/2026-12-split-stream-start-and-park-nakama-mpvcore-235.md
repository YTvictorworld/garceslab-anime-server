# The debrid stream start is split into use cases; Nakama and the mpv core are parked (#235)

Date: 2026-12
Files: `internal/debrid/client/stream.go`, `internal/debrid/client/start_stream.go`, `internal/debrid/client/cancel_stream.go`, `internal/debrid/client/slots.go`, `internal/debrid/client/language_wait.go`, `internal/parked/nakama/`, `internal/parked/mpvcore/`, `internal/nakama/` (removed), `internal/mpvcore/` (removed), `internal/handlers/nakama.go` (removed), `internal/handlers/mpvcore.go` (removed), `internal/directstream/nakama.go` (removed), `internal/directstream/stream.go`, `internal/directstream/subtitles.go`, `internal/directstream/httpstream.go`, `internal/handlers/routes.go`, `internal/handlers/anime_collection.go`, `internal/handlers/anime_entries.go`, `internal/handlers/playlist.go`, `internal/playlist/manager.go`, `internal/core/app.go`, `internal/core/modules.go`, `internal/host/parked.go`, `codegen/internal/`, `codegen/generated/`, `seanime-web/src/api/generated/`, `seanime-web/src/app/(main)/_features/layout/main-layout.tsx`, `seanime-web/src/app/(main)/_features/navigation/main-sidebar.tsx`, `seanime-web/src/app/(main)/settings/page.tsx`, `docs/architecture/overview.md`, `AGENTS.md`

## 2026-12 (refactor steps S-15 (a) and S-16c (b), #235)

Nothing changes for people using the TV. On the web, the Nakama settings tab and sidebar entry
show "Coming soon".

- **The debrid stream start** (Seanime code, `internal/debrid/client`): `stream.go` (about 1000
  lines) is split without changing behaviour. `stream.go` keeps the stream manager's types;
  `start_stream.go` has the start (choose the release and file, add it, wait for the link, hand it
  over), `cancel_stream.go` the cancels, `slots.go` the per-client slots of Garceslab Anime phase 2
  (taking a slot, events only to its client, the viewer-session observer, the slot state) and
  `language_wait.go` the fallback of #54, now the method `startFallback`. Locked by the
  characterization golden file `testdata/stream_start_characterization.golden` (twelve paths)
  recorded before the split.
- **Nakama** (watch together, sharing a library between servers) is switched off:
  `internal/parked/nakama` keeps the `Nakama` interface and the `Nakama_*` types (generated names
  unchanged), a switched-off implementation (`ErrParked`) and the 25 routes, which answer `501`
  with code `feature_parked`. Removed (kept under the git tag `before-parking` and in the commit
  before this change): `internal/nakama`, `internal/handlers/nakama.go`, the "nakama" stream of
  `directstream`, `core.App.NakamaManager`. The library collection, the anime entries and the
  playlist editor no longer merge a Nakama host's files (they never did without a connected host);
  a playlist episode from a host stops the playlist with the parked error (test
  `TestPlaylistManagerNakamaEpisodeIsParked`). The Nakama settings still load and save.
- **The mpv core** ("MpvPrism", the desktop app's embedded mpv) is switched off:
  `internal/parked/mpvcore` keeps the `InSight` interface and the `MpvCore_*` types, a switched-off
  implementation and its route (`501`). Removed: `internal/mpvcore`, `internal/handlers/mpvcore.go`,
  `core.App.MpvCore` and its mediacore backend. `player.TargetMpvCore` and
  `directstream.PlaybackTargetMpvCore` stay until `directstream` moves (S-15 (c)); nothing chooses
  them. The `directstream` and playlist lifecycle tests drive a test backend instead.
- **Codegen:** rows `parked/mpvcore` (`MpvCore_`) and `parked/nakama` (`Nakama_`); the old
  package rows are removed. Every generated name is the same; some declarations move inside their
  files.
- **Web** (Seanime code): the Nakama settings tab is disabled with the "Coming soon" tooltip; the
  sidebar entry (shown only when Nakama is enabled) is disabled; the Nakama manager and the watch
  party chat are no longer mounted, so the web never calls the parked routes.
- **Auth** (Seanime code): `internal/handlers/server_auth_middleware.go` loses the Nakama
  host-password branch and `internal/modules/profiles/webapi/public_routes.go` the three Nakama
  paths. With Nakama parked they only reached the 501 answer, and the branch reset the failed-login
  counter (on every request when the saved host password was empty), so a client could keep
  guessing the server password without hitting the limit. Test:
  `TestParkedNakamaPathsDontBypassTheFailedLoginLimit`.
