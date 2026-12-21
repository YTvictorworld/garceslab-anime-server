# Stream and progress events for the subtitle translation, and the next episode prepared while you watch (#76)

Date: 2026-12
Files: `internal/modules/playback/application/debridstream/`, `internal/modules/playback/application/preparenext/`, `internal/modules/playback/application/viewersessions/viewersessions.go`, `internal/modules/playback/domain/preparenext.go`, `internal/modules/playback/module.go`, `internal/modules/playback/prepare_next.go`, `internal/modules/library/application/continuity/`, `internal/modules/library/module.go`, `internal/modules/profiles/contracts/settings/player.go`, `internal/core/app.go`, `internal/core/config.go`, `internal/core/modules.go`, `internal/host/legacy.go`, `internal/host/module.go`, `internal/host/modules.go`, `internal/host/subtranslate.go`

## 2026-12 (automatic subtitle translation wiring and "prepare the next episode", #76)

- **Stream events on the server's event bus** (`debridstream/stream_events.go`, `start_stream.go`):
  Seanime's debrid stream start told nobody outside the stream which file a device plays. It now
  publishes `playback.stream-resolving` when the start knows the anime (the translation server
  loads its model meanwhile) and `playback.stream-ready` with the debrid service, info hash, file
  id and path, anime, episode, device and profile when the link is ready (never the link). A
  viewer session that ends publishes `playback.stream-stopped` (`viewersessions.go`, port
  `OnStopped`). The playback module gets the bus through `core.PlaybackDeps.Bus`. Tests in
  `debridstream/prepare_test.go` and `viewersessions/stopped_test.go`.
- **The external player link carries the file's translation state**
  (`ExternalPlayerLinkPayload.SubtitleTranslation`, `stream_events.go`): filled through a port the
  host wires to the subtitle translation module (`Service.StreamStatus`), with a 3 s limit; left
  out (as before) without the port or when it doesn't answer in time.
- **Episode progress events** (`library/application/continuity/progress_event.go`): every watch
  history update with a profile (the TV's `PATCH /api/v1/continuity/item` every ~15 s) publishes
  `library.episode-progress` (profile, anime, episode, position, duration). `core`'s
  `NewContinuity` constructor gets the bus. Tests in `progress_event_test.go`.
- **The next episode is prepared while you watch (#76)** (`application/preparenext/`, rules in
  `domain/preparenext.go`, wiring in `prepare_next.go`): Seanime searched for a release only when
  an episode started. Now, per profile, at half of episode N one auto-select search for N+1 runs
  with the profile's rules and no stream (`Repository.PickRelease`, silent: no status on any
  device); the choice is kept in memory, added to the debrid service at 85 % (cached or not: the
  account's slots and hourly limits; a refusal for lack of room, such as a rate limit or too
  many active torrents, drops the preparation quietly and Next searches as usual), and then
  announced as `playback.next-episode-prepared` (the translation
  prepares that file; a `NotAired` event when N+1 hasn't aired registers it in the translation's
  airing queue). Starting N+1 with auto-select takes the kept choice instead of searching again
  (`findOrTakePrepared`), only on the same debrid service and with the same auto-select profile,
  TV languages and resolution (`SelectionKey`); otherwise, and after an hour, the start searches
  as before. One preparation at a time per profile; every failure is silent. Off for the whole
  server with `SEANIME_PREPARE_NEXT_EPISODE=0` or the server setting "prepare the next episode"
  (Settings → Translation, default on). Tests in `preparenext/service_test.go` (fake clock),
  `domain/preparenext_test.go`, `debridstream/prepare_test.go`, `playback/prepare_next_test.go`.
- **New TV player preference** (`profiles/contracts/settings/player.go`): optional
  `autoTranslateSubtitles` (default on), the profile's only translation choice; every other
  translation choice is a server setting. The keys of an earlier draft (`translationTarget`,
  `translationPreset`, `translationGapFallback`, `autoSyncSubtitles`, `prepareNextEpisode`) are
  dropped when a client sends them, and profiles.db's migration 2 (`profiles` module) removes
  them from stored preferences (only the rows that have them). Tests in
  `profiles/infrastructure/settings/player_test.go` and
  `profiles/infrastructure/store/module_schemas_test.go`.
- **Host wiring** (`internal/host/subtranslate.go`, `modules.go`, `legacy.go`): the subtitle
  translation module is an active module, with adapters over core.App's profile preferences,
  AniList platform (titles, airing, character names), per-episode positions, debrid provider,
  websocket (events only to the asking device, unlogged) and the playback module's release
  choice and track probe cache; the opening's end comes from chapters titled Opening/OP. Tests in
  `internal/host/subtranslate_test.go`.
