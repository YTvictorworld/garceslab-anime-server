# A failed start in the built-in player frees its viewing slot (#257)

Date: 2026-12
Files: `internal/modules/playback/application/debridstream/ports.go`, `internal/modules/playback/application/debridstream/start_stream.go`, `internal/modules/playback/infrastructure/directstream/debridstream.go`, `internal/modules/playback/infrastructure/directstream/stream.go`, `docs/features/phase2-direct-play.md`

## 2026-12 (built-in player failure frees the slot, #257)

- **Late failures of the built-in player** (`PlayDebridStreamOptions.OnFailed`, called from
  the direct stream manager's `preStreamError`): a debrid start in the built-in player
  (`nativeplayer`) hands the link to the server's player, which loads the file in the
  background. When that load failed ("failed to load content type", "failed to load playback
  info") the start's late-failure notifier of #250 was never called, so the relayed playback
  lane stayed busy for its 90 s grace period ("Now watching" kept it, a fourth device got
  `LANES_FULL`). The start now passes its notifier in the player's options and the player
  calls it once, only for the stream it is still playing (a replaced stream's error frees
  nothing). The option is server-side only (`json:"-"`): it is not serialized and not in the
  generated web or plugin types.
- **Tests:** `TestFailedBuiltInPlayerStartFreesItsViewingSlot` (`internal/handlers`, through the
  routes; fails before the fix), `TestDebridStreamLoadFailureNotifiesItsStart`
  (`infrastructure/directstream`), `TestPlayDebridStreamOptionsHideTheFailureNotifier`
  (`application/debridstream`). See
  [phase 2 direct play](../../docs/features/phase2-direct-play.md).
