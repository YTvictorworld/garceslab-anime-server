# A failed start through the server frees its viewing slot (#250)

Date: 2026-12
Files: `internal/modules/profiles/application/lane.go`, `internal/modules/profiles/contracts/service.go`, `internal/modules/playback/contracts/start_failed.go`, `internal/modules/playback/application/viewersessions/viewersessions.go`, `internal/modules/playback/application/debridstream/start_stream.go`, `internal/handlers/testdata/playback_routes_characterization.golden`, `docs/features/phase2-direct-play.md`

## 2026-12 (failed relayed start frees the lane, #250)

- **Relayed lane** (`PlaybackLane.AcquireForStart` in
  `internal/modules/profiles/application/lane.go`): a debrid start that plays through the
  server took the single relayed lane and kept it for its grace period (90 s) even when the
  start failed, so it still showed in "Now watching" and took one of the 3 viewing slots
  (a fourth device got `LANES_FULL`). The lane now numbers its acquisitions; a failed start
  frees it again only if that start took it while it was free, nobody took it since and
  nothing plays through the server. A failed retry while the lane was already held keeps it.
- **Late failures** (`playback.WithStartFailedHook`, called by the debrid stream start in
  `start_stream.go` when the link never comes, the file can't be streamed or the player can't
  open it): the viewer sessions (`application/viewersessions`) free the lane then too.
- **Tests:** `TestFailedRelayedStartFreesItsViewingSlot` (`internal/handlers`),
  `TestFailedRelayedStartFreesTheLane`, `TestFailedRetryKeepsTheLaneItAlreadyHeld`,
  `TestLateFailureDoesNotFreeANewerStartsLane` (`application/viewersessions`),
  `TestLaneAcquireForStartRelease`. The characterization golden file changed on purpose: after
  the failed start, the local file route no longer gets `PLAYBACK_BUSY`. See
  [phase 2 direct play](../../docs/features/phase2-direct-play.md).
