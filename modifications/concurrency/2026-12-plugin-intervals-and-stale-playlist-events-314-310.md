# Plugin intervals on the timer queue, playlist events tied to their episode and playlist (#314, #310)

Date: 2026-12
Files: `internal/modules/extensions/application/plugin/ui/timers.go`, `internal/modules/extensions/application/plugin/ui/context.go`, `internal/modules/playback/application/playlist/manager.go`, `docs/development/testing.md`

## 2026-12 (plugin intervals and late playlist events, #314, #310)

- **Plugin intervals run on the timer queue** (`plugin/ui/timers.go` `addInterval`, `requeue`;
  `plugin/ui/context.go` `jsSetInterval`): Seanime's `ctx.setInterval` started a goroutine per
  interval that queued a run every period. A plugin with 50 intervals ran 49 more goroutines than
  one with a single interval, the runs queued while an interval's callback was busy still ran
  after it cancelled itself, and intervals had no order with the timeouts. An interval is now a
  timer of the context's queue (added for #303): the drain puts it back for its next deadline
  after each run unless it was cancelled, also from its own callback; missed periods are skipped,
  not run in a burst; a failing interval keeps running; stopping the context clears it, and a
  cleared queue arms nothing. Tests: `plugin/ui/timers_test.go`, `extensionrepo/goja_plugin_test.go`
  (`TestGojaPluginSetInterval*`), `extensionrepo/goja_plugin_leak_test.go`
  (`TestPluginIntervalsUseNoGoroutineEach`).
- **A late "episode ended" acts only on its own episode** (`playlist/manager.go` `episodeGen`,
  `markCompletedIfCurrent`, `playNextEpisodeAfter`): the playlist applied a player session's
  "completed", "ended" and "terminated" to whatever episode was current when they arrived, so the
  late end of an episode the user had left with "next" marked the next one as watched and skipped
  it. Each episode made current gets a number; the session that loaded it is tied to that number
  and its events are ignored once another episode is current. Tests: `playlist/manager_test.go`
  (`TestPlaylistManagerLateEndOfThePreviousEpisodeDoesNotSkipTheNext`,
  `TestPlaylistManagerEndOfTheCurrentSessionAdvancesAfterAnEarlierSession`).
- **A replaced playlist never acts on the new one** (`playlist/manager.go` `stopPlaylistIfCurrent`,
  `playFirstEpisode`, `setStateIfCurrent`): after a new playlist started, the old one's player
  "terminated" could stop it, the old one's start could play the new playlist's second episode
  (skipping its first), and the old one's player events still being handled wrote their state
  over the new playlist's. Each now checks, under the manager lock, that its playlist is still the
  current one, and queued events of a replaced playlist are dropped. Tests:
  `playlist/replace_playlist_test.go`. See `../../docs/development/testing.md`.
