# Go tests
<!-- summary: Go tests: the known-failing list, data races and the race detector, keeping tests deterministic, characterization tests of startup, settings and playback, the playlist / media player flake (#10), custom sources during an extension reload (#72), SQLite "disk I/O error (5898)" under load (#162), panics in playback background goroutines (#336) -->

How the Go test suite runs, which tests are skipped, and how to keep new tests deterministic.
Running the checks themselves is described in
[CONTRIBUTING.md](../../CONTRIBUTING.md#running-the-checks).

## Known-failing tests

`scripts/check.sh` (and CI) skips the tests listed in
[`.github/scripts/known-failing-go-tests.txt`](../../.github/scripts/known-failing-go-tests.txt). They
already fail on a clean Seanime v3.10.5 checkout, mostly because they need fixtures Seanime keeps out of
git or a desktop session. When you fix one, remove it from the list in the same pull request.

A flaky test is not a known failure: find the cause instead of adding it to the list. To shake out
flakes, run the package many times with the race detector:

```sh
go test -race -count=200 ./internal/modules/playback/application/playlist/
```

## Data races

Run the package you change with the race detector (`go test -race -count=20 ./internal/<pkg>/`).
A race is a real bug even when the test passes most of the time.

- **A goroutine that captures a variable the caller keeps changing** (playback completed event,
  #66): `go func() { … _ps … }()` followed by `autoSyncCurrentProgress(&_ps)` races. Pass a copy
  as an argument (`go func(_ps PlaybackState) { … }(_ps)`).
- **Create a goroutine's cancel function before starting it** (manual progress tracking, #212):
  a `context.WithCancel` made inside the goroutine and stored in a field is read by the stop
  request before it exists, so the stop is lost and the goroutine runs forever. Create it in the
  caller, store it under a lock, and have the goroutine wait on `ctx.Done()` instead of sleeping.
- **A package-level cache needs a lock** (local files, #213): `db_bridge`'s cached local files
  were two package variables that every request read while scans and edits wrote them. Keep a
  cache's fields together behind a `sync.RWMutex` (or an `atomic.Pointer`), with accessor
  functions that tests use to reset it.
- **Test fakes are called from goroutines too** (video core tests, #66): a fake that records what
  was sent needs a mutex, and the test reads a copy.
- **One goroutine per goja runtime** (extension `fetch`, #64): runtimes driven by a scheduler
  run every JS call through `scheduler.Schedule`. Provider runtimes from the pools have no
  scheduler: code that runs JS on them, or reads promise state and results, holds
  the runtime's lock (`goja_runtime.Manager.RuntimeLock(vm)`, the lock `BindFetch` was given; a
  test that binds `fetch` itself passes a mutex and holds it) and waits with
  `gojautil.WaitForPromiseLocked`, so the request
  goroutine of a `fetch` (which settles its promise under that lock, #271) can run in between.
  Read JS values (like an `AbortSignal`) before handing work to another goroutine.
- **A goja runtime is used by one goroutine at a time** (plugins, #62): everything that touches a
  plugin's JavaScript runtime runs through its scheduler (`scheduler.Schedule`), including the
  `$ui.register` callback. Tests that read JS values, promise state or cancel watchers do it
  inside `scheduler.Schedule` too, which also waits for the work queued before them. That
  includes the script that starts an async call (`ctx.anime.getAnimeEntry`, #120): the call
  settles its promise with a scheduler job, which can run while a `vm.RunString` from the test
  goroutine is still returning.
- **Every goja runtime has exactly one owner** (plugin hooks, #154): the plugin UI runtime is
  owned by its scheduler; a hook pool runtime or a provider runtime is owned by whoever holds
  the runtime's lock (`goja_runtime.Manager.RuntimeLock(vm)`; a package-level registry until
  S-18b (e)). A hook holds it for as long as it runs (`goja_runtime.Manager.Run`),
  and `$await` on a pool runtime releases it only while it waits. A binding that runs a callback
  later (`$store.watch`, `$storage.watch`, custom-client actions, `$osExtra.asyncCmd`, `fetch`,
  ChromeDP) sends it to the owner of the runtime that registered it: the UI scheduler for the UI
  runtime, the runtime's own `gojautil.RuntimeQueue` (which takes the lock) for a pool runtime.
  Never schedule a pool runtime's callback on the UI scheduler, and never run a UI runtime
  callback under the runtime's lock: either way two goroutines run JS on one runtime at once. The
  tests in `extensionrepo/goja_plugin_pool_owner_test.go` (`internal/modules/extensions/application/`) force that overlap.
- **A value written by a background goroutine and by a request** (AniList cache, #60): the
  collection tracking goroutine and the cache invalidation both set the "last fetched" time.
  Use an atomic (or a small mutex) for a single value shared like this.
- **Background work must be stoppable, and tests stop it** (AniList cache, #118): a goroutine
  started by a constructor that nothing can stop outlives the test and writes into its
  `t.TempDir()` while Go removes it ("TempDir RemoveAll cleanup: directory not empty"). Give the
  type a `Close` that cancels the work and waits for it, and call it in `t.Cleanup` (registered
  after `t.TempDir()`, so it runs first).
- **Wait for every goroutine the type started, not only the first one** (playback media core,
  #279): the coordinator's `Close` stopped its event loop but not the shared effects goroutine,
  which was still saving and trimming the watch history when the test removed its temp dir.
  Start each goroutine through one tracked helper (`goTracked` in `mediacore`) and refuse new
  ones once stopping has begun. Split stopping in two: `Close` only signals (cancels a context
  their calls use, closes the channels they read) and never waits, so a callback running on one
  of those goroutines can call it; `Shutdown(ctx)` calls `Close`, then waits for them until
  `ctx` ends and logs what is still running. Give the server's shutdown a bounded context, so a
  stuck callback can't hang it (the playback module waits 10 s); tests stop it with `Shutdown`.
  Tests: `TestCoordinatorCloseWaitsForWatchHistoryWrite`, `TestCoordinatorCloseFromEventCallbacks`,
  `TestCoordinatorShutdownGivesUpOnStuckCallback`.
- **No bare `go` for work that writes to a database or a data folder** (profiles mark watching,
  #315): a route started the mark watching with a bare `go` and returned, so the write could
  still be running while the test closed `profiles.db` and removed its temp dir ("TempDir
  RemoveAll cleanup: directory not empty"). Start it through the owner's tracked helper (the
  profiles runtime's `background.start`), give the owner a `Shutdown(ctx)`, and stop it in the
  server's cleanup before the database closes and in `t.Cleanup` registered after the database's
  (so it runs first). To reproduce such a failure, add a short random sleep at the start of the
  suspected goroutine and run the test with `-count=100`.
  A handler's write that outlives its request goes through `App.RunInBackground` (the first
  setup's streaming saves, #325), which the server's cleanup waits for with
  `App.ShutdownBackground`. Test: `TestFirstSetupStreamingSavesAreWaitedForWhenTheServerStops`.
- **The server's cleanup runs last added first** (#325): `core.App.Cleanup` runs its functions
  like `defer`, so a database `NewApp` opens closes after the modules added later stop. Add a
  function that closes something before the functions of the parts that use it. Before, the
  playback module's last progress save ran after `profiles.db` had closed. Test:
  `TestShutdownClosesProfilesDBAfterThePlaybackModuleFinishes` (`internal/host`).
- **Wait for the state and for its event** (#326): when code changes state under a lock and
  sends the matching event after unlocking (the viewer sessions registry ends a session, then
  sends `viewer-session-ended`), a test that waits only for the state can record the event one
  step late. Wait for both. Likewise, a fake process's marker file only says the process wrote
  a line, not that the server read it: wait for what the server does with the line (the
  transcoder marks the segment ready). To reproduce, add a sleep between the two steps.
The race detector finds two goroutines touching the same memory without synchronisation. A race
is a real bug even when the test passes most of the time: it is the usual reason a test is
"flaky". Run the package you change with it before you open a pull request:

```sh
go test -race -count=20 ./internal/modules/releases/application/matching/
```

Races fixed so far, and the pattern to avoid:

- **Shared variables in a parallel loop** (library scan, #56): `lop.ForEach` runs its callback in
  parallel. Assigning a variable captured from the outer function (`media = event.Media`) is a
  race; copy it into a per-iteration local first (`media := media`).
- **Slices appended from many goroutines** (scan summary, #56): guard them with a mutex, or
  collect results per index.
- **A test ends while its goroutine still runs** (debrid downloads, #47): a download goroutine
  outlives `downloadTorrentItem` and still triggers hooks and reads `DownloadAttempts` at the end
  (it read the global hook manager until S-18b (d)). A test that restores such values in
  `t.Cleanup` must first wait for the goroutine
  to finish (`waitForDownloadsBeforeCleanup` waits until its `ctxMap` entry is gone, the
  goroutine's last step). Cleanups run in reverse order, so register the wait last.
- **Don't replace a shared field that other goroutines read without a lock** (torrent search
  caches, #58): `reloadExtensions` swapped `animeProviderSearchCaches` while searches read it.
  Mutate the synchronised map in place (`Clear()`) instead of assigning a new one.
- **Don't hand JavaScript a struct a goroutine is still writing** (plugin downloads, #161): goja
  reads a Go pointer's fields by reflection whenever the script touches them, so passing the
  download progress to a `watch` callback or returning it from `getProgress` raced with the
  download goroutine. Update shared state under a lock and give the runtime a copy taken under
  the same lock (`DownloadProgress.snapshot`). Regression test:
  `plugin/downloader_test.go` (`-race`).
- **Never change a cached settings value in place** (transcoding and torrent streaming settings,
  #205): `Get…Settings` returns the cached value, shared by every reader. The first setup turned
  transcoding and torrent streaming on by changing it before saving, and the mediastream module
  filled in the default ffmpeg and ffprobe paths in it, while the modules refresh and other
  requests read it. Build a changed copy (`next := *prev`) and save it, or swap it into the cache
  (`ReplaceCachedMediastreamSettings`). The transcoding settings are cached in a settings store
  since S-15 (d) (`Database.MediastreamSettingsStore`, a compare-and-swap replaces the cached
  value); the torrent streaming settings are cached in a store each database creates for itself
  (#304; it was the package variable `CurrTorrentstreamSettings`, read and written under a lock). Regression tests (`-race`): `settings/webapi/getting_started_player_settings_test.go`,
  `modules/playback/infrastructure/transcoder/settings_copy_test.go`,
  `database/db/player_settings_race_test.go`.
- **A settings save restarts the transcoder while the player reads it** (#243): the transcoder's
  settings, running cassette, folders and loaded file are behind locks, each request uses one
  cassette, and restarts are serialized. Regression test (`-race`):
  `modules/playback/infrastructure/transcoder/settings_race_test.go`.
- **A value computed in the background and read by requests needs a lock or an atomic**
  (library size, #233): `UpdateLibrarySize` wrote `App.TotalLibrarySize` from a goroutine while
  the library collection read it. It is an `atomic.Uint64` behind `App.LibrarySize()` now.
  Regression test: `core/watcher_test.go` (`-race`).
- **"Server ready" and the AniList account are atomic** (#348): the AniList refresh's goroutine
  set `App.ServerReady` while every `/status` read it, and a login, logout or refresh replaced
  the account (`App.user`) while requests read it. They are an `atomic.Bool` behind
  `App.ServerReady()` and an `atomic.Pointer` behind `App.GetUser()` now; the refresh goroutine
  also has its own `err` instead of the caller's. Regression tests (`-race`):
  `host/legacyapp/server_ready_race_test.go`. The global event sender (`events.GlobalWSEventManager`)
  was a package variable that every new event manager replaced while the AniList cache's
  background checks of an app created earlier read it (the mobile route tests under `-race`); it
  is an atomic pointer read with `events.GlobalWSEventManager()` now. Regression test:
  `events/global_manager_race_test.go` (`-race`).
- **The settings in use are replaced, never written while read** (#318): `App.Settings` and
  `App.SecondarySettings` were fields that every settings save replaced while requests read
  them. They are atomic pointers now: read them with `App.Settings()` and
  `App.SecondarySettings()` once per request and use that copy (two reads can see two different
  saves); replace them with `SetSettings`, `SetDebridSettings`, `SetDummyDebridSettings`.
  Regression test: `host/settings_refresh_race_test.go` (`-race`).
- **Every value a settings save replaces is atomic, and settings readers get copies** (#331):
  the library folder (`App.LibraryDir()`) and the updater's channel and "check for updates"
  switch (`Updater.UpdateChannel()`, `SetUpdateChannel`, `SetEnabled`) were plain fields too.
  `Database.GetSettings` returns a copy that shares nothing with the cache, and
  `UpsertSettings` caches a copy of what it saves, so `App.Settings()`, the cache and each
  caller's value are separate. A cleanup a refresh registers is added once (`sync.Once`), not
  on every save. Regression tests: `host/settings_save_races_331_test.go`,
  `updater/updater_test.go`, `database/db/settings_copy_331_test.go` (`-race`).
- **The updater's cached latest release is behind a lock** (#334): the update check wrote it
  and its "already checked" flag while the releases cron job and the "check for updates" route
  reset the flag. Read it with `Updater.LatestRelease()`. Regression test:
  `updater/release_cache_334_test.go` (`-race`).
- **A plugin can be unloaded from another goroutine while it starts** (#271): a UI that crashes
  unloads the plugin from the goroutine that waits for the UI, while `init` may still register
  hooks on the loader. The list of hooks to unbind is changed under one lock (`hooksMu`), and
  the hook pool, which creates runtimes on the goroutine of the hook that needs one, records the
  plugin's storage under another (`storageMu`). Regression tests (`-race`):
  `TestPluginUICrashDuringInitUnbindsEveryHook` and
  `TestPluginUnloadWhileHooksCreateRuntimesDoesNotRace` in `extensionrepo/goja_plugin_leak_test.go`.

## Keeping tests deterministic

- **No sleeps.** Wait for a condition (`require.Eventually`, a channel) rather than a fixed delay.
- **Know which setters are asynchronous.** If a setter starts a goroutine, a test that uses the value
  right after the call races with it. Prefer setters that store the value before returning and only run
  listeners in the background.
- **Stop background work in `t.Cleanup`**, so a goroutine from one test can't touch the next test's
  state.
- **Test the "not configured" path.** A dependency that is optional on a real server (a media player,
  a debrid provider, AniList) needs a test where it is missing. The settings are one too: they
  are nil until first saved (a new server, the mobile server), so read them with the nil-safe
  getters (`Settings().GetLibrary()`); "check for updates" panicked on them (#348,
  `modules/system/webapi/check_for_updates_test.go`).

## Characterization tests of startup and the settings (#110)

Before refactor step S-07 replaces the settings global, these tests lock what startup and saving
the settings do today, right or wrong (`internal/core` has no tests of its own). When one of them
has to change, the behaviour changed: say so in the pull request.

- `internal/database/db/settings_characterization_test.go`: the settings cache. With an empty
  database, `GetSettings` returns empty settings (ID 0, no sections), caches them and writes
  nothing; `UpsertSettings` caches a copy of the caller's value; while the cache is full the
  database is never read; a restart reads the row once; a failed save keeps the cache; every
  reader gets its own copy, so changing it changes nothing for the others (#331; before, every
  reader shared one value).
- `internal/local/settings_characterization_test.go`: the offline-mode settings were never cached
  (offline mode is parked since S-16a, #155; the test is under the git tag `before-parking`).
- `internal/host/settings_characterization_test.go`, with the real startup in a child process
  (like the smoke test, so no global leaks between runs):
  - `TestSettingsAfterStartupAndSave` reports what `core.NewApp` leaves in the cache and in
    `core.App.Settings` (separate copies since #331), what a save changes before and after
    `InitOrRefreshModules`, and which modules are built again on every refresh (the media player
    and torrent client modules) or kept (playback manager, auto scanner), on an empty data folder
    and after a restart with saved settings;
  - `TestSettingsSavedThroughTheAPI` saves as the web does (`POST /api/v1/start`,
    `PATCH /api/v1/settings`, `PATCH /api/v1/settings/path`) and checks the answer, the `settings`
    websocket event, the next `GET /api/v1/settings`, how many times the modules are refreshed,
    and what a restart reads back.

The two `internal/host` tests run the server with `GORACE=log_path=…` and read its race reports:
**any race fails the test**, with the report in the test output. When they were written, saving
the settings on a running server made four data races in legacy code (#109); those are fixed,
each with a regression test next to its package that fails under `-race` without the fix:

| Race | Fix | Test |
|---|---|---|
| Auto scanner: `Start` and a scan read the settings that `SetSettings` replaces | read through the lock | `internal/library/autoscanner/settings_race_test.go`; the auto scanner is parked with the local library scanner since S-16b, the test is in the history of `main` before that step |
| Auto-downloader: its loop and a run read the settings that `SetSettings` replaces | read through the lock (`currentSettings`); `SetSettings` and `Run` send on the loop's channels after releasing the lock, so the loop can't block on it | `internal/library/autodownloader/settings_race_test.go`; the auto-downloader is parked since S-16a (#159), the test is under the git tag `before-parking` |
| Discord presence: `SetSettings` wrote into the shared settings value it was given | works on its own copy (build the new value apart, never change a shared one in place) | `internal/discordrpc/presence/settings_test.go`; Discord presence is parked since S-16a (#123), the test is under the git tag `before-parking` |
| Torrent streaming: the media player listener read the subscriber field that the next call replaces | the listener gets its subscriber as an argument | `internal/torrentstream/playback_test.go` |
| The handlers' caches between requests (the AniList anime and manga tag lists, the API docs, the newest log name) were plain package variables that concurrent requests read and wrote, and an AniList refresh cleared the tag lists from another goroutine (#344) | atomic pointers, then fields of each handler when the routes moved into modules (S-19 (b)) | `internal/modules/catalog/webapi/anilist_tags_race_test.go`, `internal/modules/system/webapi/package_caches_race_test.go` |

## Characterization tests of the startup routes and the background jobs (S-19, #320)

Refactor step S-19 empties `internal/handlers` and `core.App` into modules. Before it moves
anything, these tests lock what the server mounts and runs:

- `internal/host/startup_routes_characterization_test.go` (`TestCharacterizationStartupRoutes`):
  every route (method and path) of the normal server, built as `startAppLoop` builds it, in
  `internal/host/testdata/startup_routes.golden`. `mobile/mobile_test.go`
  (`TestCharacterizationMobileRoutes`) does the same for the mobile server
  (`mobile/testdata/mobile_routes.golden`; it mounts fewer modules). A handler that moves keeps
  its route, so the files don't change; when a route is added or removed on purpose, rewrite them
  with `-update-golden` and say so in the pull request.
- `internal/cron/cron_test.go`: the background jobs (the AniList refresh for a real or a simulated
  account, the release check, the announcements): which run online, that none runs offline, that
  the refresh needs the library settings, and that a panic in it is recovered. The intervals are
  injectable (`runJobs`), and the jobs stop with a context in tests.
- `internal/modules/library/webapi/anime_entries_silence_characterization_test.go` and
  `internal/database/db_bridge/autoselect_profile_characterization_test.go`: the "row not found"
  answers of the silence status and the server's auto-select profile, before those packages
  stopped importing GORM (`db_bridge` still queries through `db.Gorm()`).

## Database migrations (S-20, #323)

Versioned migrations per module ([database migrations](../architecture/database-migrations.md))
must leave existing files as they are. The tests:

- `internal/shared/sqlitex/migrate_test.go`: the migrator itself (each pending version runs once,
  in order, in a transaction with its row; a failed one rolls back and runs again next time; a
  newer file is refused; version 1 is adopted when all its tables exist; GORM's `AutoMigrate`
  works inside a migration).
- `internal/modules/profiles/infrastructure/store/module_schemas_test.go`: profiles.db split per module. A new file gets
  the old list's exact schema (`sqlite_master`, sorted); a file made by the old list, with a row in
  every table, keeps its schema and rows; a file from before phase 4 gets the old version 2 step;
  a second run changes nothing; an older build (the old list) opens a file made by the new code.
- `internal/host/database_migrations_test.go`: seanime.db. A new file gets the same schema as the
  old `AutoMigrate` call (extra models first, then `internal/database`'s list); a file made the old
  way, with data, keeps its schema and rows over two starts; one `schema_versions` row per
  migration. `TestSettingsV2DropsTheOldDefaultOnAFileFromTheFirstS20Code`: a file from the first
  S-20 code (settings version 1 with the `DEFAULT true` of #337) gets settings version 2, ends
  with the same columns as a new file and keeps a stored false. `TestSeanimeDBSchemasOnAFileFromTheOldCode` builds the
  old file from a fixed snapshot of v1.1.0's schema (`testdata/seanime_db_v1.1.0_schema.sql`).
  `TestDebridTableAfterAStartWithoutTheModuleModels` and, in `internal/host/seanimedb`,
  `TestANewModelFieldReachesAFileWithVersion1Recorded`: the additive AutoMigrate of every start.
  `internal/shared/sqlitex`: `TestMigrateFromTwoHandlesAtOnce` (two processes at once).
- `scripts/migrations-check.sh <copy of a data folder>`: the same checks on real files (see the
  page above).

## Tests that need the app database (S-19 (c), #350)

Since S-19 (c) the app database (`internal/database/db.Database`) is built from the tables'
code of the modules that own them, which only `internal/host/seanimedb` may put together, and a
package's own test files can't import it (it imports most of the server: an import cycle). A test
package that opens it through `internal/testutil` (`env.NewDatabase`, `env.MustNewDatabase`,
`testutil.OpenDatabase`) registers it once, in an external test file
(`database_opener_test.go`, package `<name>_test`, whose `init` runs before every test of the
binary):

```go
func init() { testutil.UseDatabaseOpener(seanimedb.OpenForTests) }
```

Without it the test fails with "testutil: no database opener". `internal/database/db`'s tests are
black-box tests (package `db_test`) of the app database, opened with `seanimedb.OpenForTests`; they
still lock the behaviour of the settings, debrid, library and catalog parts.
`TestAccountAndThemeCachesConcurrentReadsAndSaves`, `TestAccountAndThemeCachesArePerDatabase` and
`TestMediaFillerCacheConcurrentReadsAndSaves` (`internal/database/db`) are the regression tests of
the account, theme and filler caches, which were package variables and an unguarded field (data
races under `-race`).

## Characterization tests of every route's answer (S-19 (b), #344)

Before S-19 (b) moved the last route files of `internal/handlers` into modules, golden files were
recorded on `main` of every route's answer, and they didn't change while the files moved:

- `internal/host/route_responses_characterization_test.go`
  (`TestCharacterizationRouteResponses`, `testdata/route_responses.golden`): the normal server,
  built as `startAppLoop` builds it, gets one representative request per route (the path with its
  parameters filled in; no body for GET and HEAD, a JSON body that doesn't parse for the others,
  so a route answers before it changes anything and the file shows whether its check runs before
  or after it reads the body), from another machine of the network, from a foreign page and (for
  the reading routes) from the server's own page, in each access mode: no password, password
  without the token, strict mode, every feature switched off, both, profiles required. The file
  holds each answer's status, content type and JSON shape (keys and types two levels deep, error
  messages in full). Separate sections lock the middleware order (which check answers first when
  several would refuse), the CORS and client identity headers, and the failed-login and websocket
  upgrade limits. Each probe comes from its own client address, so the limits (per address) of one
  probe don't change another's answer. The routes that reach the internet on such a request
  (AniList details, the changelog, the marketplace, ...) and the 30-second CPU profile are listed
  in the test and only their access checks are recorded; the result is the same with and without
  network (checked with `unshare -rn`).
  Since #348 it also probes from a public address, from the tailnet (a Tailscale address, as the
  TV app and as the web page opened over Tailscale), with every method but GET from the local web
  page, and in strict mode with a password (the request has the token). A last section sends the
  extension routes a body that parses, from the clients their extension management guard refuses
  (the guard runs after the body is read, so the other probes never reach it). These rows lock
  what happens today: the tailnet counts as the home network, strict mode without a password
  refuses it like any other machine, and with a password it lets it in except for the actions
  that need this machine's own web page (the web page over Tailscale counts as one). Removing the
  strict local-only guard or the extension management guard, or treating every address as a
  Tailscale one, fails the test (each was checked).
- `mobile/route_responses_characterization_test.go`: the mobile server's routes, from another
  machine, without a password.

The route tests that were `internal/handlers`' (profiles, viewers, playback, settings privacy,
TV updates, ...) moved to `internal/host` with their golden files, unchanged; they mount the
modules with host's own `newWebModules`. The unit tests of a moved file went with it into its
module's `webapi/`.

## Characterization tests of the anime library (#165)

Before step S-17a split `internal/library/anime` (the anime and episode model to
`internal/catalog/anime`, `LocalFile` to `internal/releases/localfile`), the
`*_characterization_test.go` files of that package locked what it did, right or wrong. They moved
with the code: the `LocalFile` ones are in `internal/releases/localfile`; since S-17b P4 the
schedule and `NormalizedMedia` ones are in `internal/catalog/anime`, the profile one in
`internal/modules/catalog/contracts/anime`, and the rest (episodes, entries, collections,
playlists) in `internal/library/entries`. They build their data in memory (`characterization_fakes_test.go`):
the AniList fixtures in `test/testdata` are kept out of git, and nothing calls the network. The
metadata provider is the real one with `GetAnimeMetadata` answered from a map (a media without an
entry gets an error, never a request), and the platform only answers `GetAnime`.

They cover the episode model, entries, download info, episode collections, the library
collection, missing and upcoming episodes, the schedule and its caches, playlists,
`NormalizedMedia` and `LocalFile`. In CI the package's coverage went from 12.7 % to 92.0 %.

When a test locks something that looks wrong, a comment in the test says so. The main ones:

- **Fixed in S-17a:** the schedule showed Completed and Paused anime (#158;
  `TestCharGetScheduleItemsByListStatus` has one row per list status), and an anime being
  rewatched vanished from the library lists and "Continue watching" when nothing was in
  "Watching" (#163; `TestCharNewLibraryCollectionRepeatingOnly` is its regression test).
- `Entry.FindMainEpisodes` filters the main episodes but returns all of them, and
  `Entry.HasWatchedAll` panics on an empty (not nil) episode list.
- Missing episodes leave out Completed and Dropped anime, but not Paused ones; upcoming episodes
  only leave out Dropped ones.
- `GetMediaIdsFromLocalFiles` returns one `0` per group before the IDs.
- `FetchNormalizedMedia` still calls AniList after a cache hit.

## Characterization tests of the AniList connection (#180)

Before step S-17b moves the AniList code into the `catalog` module, `*_characterization_test.go`
files in `internal/api/anilist`, `internal/platforms/anilist_platform` and
`internal/platforms/shared_platform` lock what it does, right or wrong. They move with the code:
since S-17b phase 2, the ones of `internal/api/anilist` are in
`internal/modules/catalog/contracts/anilist` (generated types and helpers) and
`internal/catalog/anilistapi` (the client); since phase 3, the cache layer's are in
`internal/catalog/anilistcache` and the platform's and its shared helpers' in
`internal/catalog/anilist_platform` (the helpers' tests have their own copy of the in-memory
client, `shared_characterization_fakes_test.go`). Nothing calls the real AniList API and no real
token is used:

- The AniList client (`internal/catalog/anilistapi`) talks to a local test server (`characterization_fakes_test.go`,
  `newFakeAniListServer`), selected as a custom AniList endpoint on the test's own
  `anilist.Transport` (the app has one, shared by all its clients) and switched back to the
  official one at the end. The helpers that only send raw queries get an in-memory client.
- The platform and the cache layer use in-memory clients. The platform tests build the platform
  with `NewAnilistPlatform` and a fake custom source extension, then close the cache layer and
  talk to the fake directly, except the tests that check the two together. Since the two-level
  catalog cache (#203) they build it as the app does, with the catalog cache in front of the
  cache layer (an empty `catalog-cache.db` in the test's temporary folder).

They cover each AniList operation (name, variables, token rules, answers and errors), the raw
query path, the search and missed-sequel helpers, the collection and media helpers, the
platform's reads, collections and list changes, the schedule, and the cache layer
(network first with the cache as a fallback, when AniList is marked down, keys, bounded caches,
what list changes invalidate, `Close`). The cache layer's tests still lock network first: it is
how the layer answers by itself (per-user data in the app; everything without a catalog cache).
`TestCharCacheLayerBehindTheCatalogCache` locks the app's configuration since #203: catalog
reads cache first, per-user data network first. The catalog cache's own tests
(`internal/modules/catalog/infrastructure/catalogcache`, a fake AniList client and a fake clock)
cover memory eviction, the disk across a restart, times to live, one AniList call for identical
requests, expired answers when AniList fails, per-user data not cached, and the cleanup
([docs/features/catalog-cache.md](../features/catalog-cache.md)). In CI (before the move) the coverage went from 3.3 % to 66.0 %
(`api/anilist`; 92.0 % of its hand-written code), 0 % to 99.4 % (`anilist_platform`) and
39.5 % to 84.0 % (`shared_platform`).

Two things to know when you add tests there:

- Each cache layer of a test gets its own health state (`anilistcache.NewHealth()`, the
  loops not started); the app has one, shared by all its cache layers and started in
  `core.NewApp`. Any client type can be given to `NewCacheLayer` (until #190 the health state
  kept the last client in a bare `atomic.Value`, which panicked on a second client type, and the
  tests wrapped every fake in one `boxedClient` type).
- The fakes fail `BaseAnimeByID(1)`: that is the request of the process-wide AniList health
  check (`Health.Start`), which would otherwise mark AniList "working" again in the middle of a
  test that marked it down.

When a test locks something that looks wrong, a comment in the test says so. The ones found
there are all fixed now; the test that locked each one is its regression test:

- **Fixed in #184:** the cache layer's fallback to the cached collection with relations never
  worked (it was read under the key of the plain collection).
- **Fixed in #185:** the collection cache had one key for every user; the anime and manga
  collections are now cached per user name.
- **Fixed in #186:** the anime search cache key left out the tags.
- **Fixed in #187:** the web's anime and manga search caches printed genres and tags as pointer
  addresses, so a search with a genre or a tag was never served from them.
- **Fixed in #188:** the anime search sent the country filter, but its query didn't use it (the
  search page's query now does; the generated `ListAnime` query is unchanged).
- **Fixed in #189:** a date with only a year or a month showed as the day before.
- **Fixed in #190:** `NewCacheLayer` panicked when a second kind of client was given to the same
  health state.
- **Fixed in #191:** `SetAnilistClient` didn't close the cache layer it replaced (a #148 leftover).
- **Fixed in #192:** the progress update hooks' errors were ignored.
- **Fixed in #193:** several helpers panicked on missing data (no title, no list, nil media, a
  sequel without a status).
- **Fixed in #194:** the relation tree followed both directions whatever was asked for, and
  waited for its requests with a busy loop.
- **Data race #181 (fixed in #183):** the cache layer read the collection it returned in a
  background goroutine while the platform was still changing it. The platform tests now read
  collections through the cache layer, as the app does.
## Characterization tests of the debrid providers (#202)

Before step S-13 moved the debrid provider contract and the provider adapters into the `debrid`
module (`internal/modules/debrid`), tests locked what they did, right or wrong; they moved with
the code and still pass unchanged. Every adapter talks to a fake API on
`httptest`; nothing calls a real debrid service and no real key is used (the tests use
`test-key`):

- `internal/modules/debrid/infrastructure/torbox/requests_test.go` (`newRecordingTorBox` records every request): the
  headers (`Bearer` key, `User-Agent`, content type), adding a torrent (one already in the account
  is reused, matched case-insensitively, else only the magnet is posted as a multipart form),
  the stream link (ready at once with one look at the torrent, polled every 1.5 s, cancelled,
  given up after 5 failed looks), the whole-torrent download link (a zip), the torrent list (at
  most 500, newest first) and its mapping, the status table, deleting, and the error messages;
- `internal/modules/debrid/infrastructure/{realdebrid,alldebrid,premiumize}`: settings, authentication (AllDebrid and
  Premiumize call their API, Real-Debrid and TorBox only keep the key), the torrent list and
  its mapping, the status tables, and Premiumize's transfer → info hash memory and its
  `HashStore`;
- `internal/modules/playback/application/debridstream/video_files_test.go`: `filterVideoFiles` (was
  `debrid.FilterVideoFiles`);
- `internal/modules/playback/application/debridstream/providers_test.go`: which adapter `InitializeProvider` builds for
  each name (only TorBox and Real-Debrid, whose authentication makes no request);
  `internal/modules/debrid/module_test.go` checks the module's factory for every name;
- `internal/modules/debrid/infrastructure/sqlite/transfer_hashes_test.go`: the transfer hash
  table and the Premiumize hash store (were in `database/db` and `debrid/client`);
- `internal/database/db/debrid_settings_characterization_test.go`: the debrid and dummy debrid
  settings caches.

Things they lock that look odd (a comment or the test name says so):

- `GetDebridSettings` never caches what it reads: after a restart every call reads the row again
  and returns a new value; `GetDummyDebridSettings` caches its first read. Both caches are
  filled by `Upsert` with the caller's own value.
- TorBox's torrent list keeps the first 500 entries TorBox returns, then sorts them; AllDebrid's
  list is sorted by id as text; AllDebrid sends the key in the query string to delete a torrent.
- Real-Debrid builds an "active" filter for its torrent list but never sends it.

While writing them, the race detector found a data race in the two settings caches: #201, fixed
by the S-13 move into the settings stores. Regression test:
`TestDebridSettingsConcurrentReadsAndSaves` (`internal/database/db/debrid_settings_race_test.go`),
which fails under `-race` on the code before S-13.

In CI (before the move) the coverage went from 64.6 % to 90.0 % (`debrid/torbox`), 14.0 % to 24.8 %
(`debrid/realdebrid`), 0 % to 27.9 % (`debrid/alldebrid`), 0 % to 36.3 % (`debrid/premiumize`),
0 % to 100 % (`debrid/debrid`), 61.4 % to 62.7 % (`debrid/client`) and 28.8 % to
36.6 % (`database/db`).

## Characterization tests of the library lists, progress and continue-watching (#211)

Before step S-17c moves the library (the per-profile lists and progress, the watch continuity,
the progress side of the playback manager, the playlist tables and the silenced entries) into
the `library` module, tests lock what it does today, right or wrong. They use an in-memory
`profiles.db` (`store.Open("")`), a temporary `seanime.db` and fakes; nothing touches real data:

- `internal/modules/library/infrastructure/sqlite/history_characterization_test.go` (was `internal/profiles/history`, moved in S-17c): the per-profile watch history
  store (`watch_history` and `episode_progress`): no profile, invalid items, the upsert rules,
  the "completed" flag, per-profile reads, delete, trim, the `ON DELETE CASCADE` when a profile
  is removed, database errors;
- `internal/modules/library/application/continuity/continuity_characterization_test.go` (was `internal/continuity`, moved in S-17c): the pluggable history store and its
  background context, per-profile settings, the 5 % / 90 % rules, store errors and panics, and
  the four hooks (with a private hook manager);
- `internal/library/playbackmanager/progress_characterization_test.go` (removed when the desktop
  playback manager was parked, #143): the event names, the current media, the pulled states, the
  progress sync and the automatic sync, and the manual tracking lookups;
- `internal/database/db_bridge/library_characterization_test.go`: the local files cache, the
  shelved local files (the playlist and legacy playlist queries moved with their tests to
  `internal/modules/library/infrastructure/playlists` in S-17d);
- `internal/database/db/library_characterization_test.go`: the silenced entries and the "auto
  update progress" switch;
- `internal/modules/library/infrastructure/localplatform/library_characterization_test.go` (was
  `internal/profiles/localplatform`, moved in S-17d): what the list tests next to it didn't lock (delete by entry id, order, custom sources, the collection cache).

Things they lock that look odd (a comment or the test name says so). **Fixed in the `fix` PR
after S-17c**, each with its regression test: the "auto update progress" panic (#218), the empty
playback state of a manual sync (#219), delete by entry id (#220), the `episode_progress` rows
left behind and the "completed" flag cleared by a rewatch (#221), and the hooks run under the
continuity lock (#222). Still as they were:

- (fixed, #220) Deleting a list entry by entry id ignored the media id it is given.
- (fixed, #221) Deleting a media from the watch history kept its `episode_progress` rows, and the
  "completed" flag of an episode was cleared again when it was rewatched from the start.
- Continuity saves the position even with "watch continuity" off; an existing item keeps its
  first file path; an item below 5 % or at 90 % counts as missing for one media but stays in the
  whole list; the "stream episode requested" hook gets no episode or media id.
- (fixed, #219) A manual progress sync stored and sent an empty playback state marked "progress
  updated".
- (fixed, #218) "Auto update progress" panicked when the settings had no library section
  (before the first setup).
- Saving a playlist always inserts a new row and doesn't return its id; playlists whose episodes
  aren't valid JSON are skipped silently.

While writing them, the race detector found two data races: #212 (stopping the manual progress
tracking right after starting it is lost, and the tracking runs forever) and #213 (the local
files cache). Each has its own fix PR with a regression test.

In CI the coverage went from 0 % to 98.4 % (`profiles/history`), 0 % to 61.2 %
(`database/db_bridge`), 81.8 % to 93.2 % (`continuity`), 62.4 % to 67.0 %
(`library/playbackmanager`), 82.6 % to 86.6 % (`profiles/localplatform`) and 36.3 % to 41.1 %
(`database/db`); `library/entries` stays at 92.3 %.

## Characterization tests of playback (#235, #240)

Before step S-15 moved playback into its module (`internal/modules/playback`), golden files
locked what it does, recorded on `main`; they pass unchanged after the moves. Regenerate one only
on purpose, with `-update-golden` on its package:

- the debrid stream start as a state machine (`application/debridstream/stream_characterization_test.go`),
  direct-stream byte serving with Range requests (`infrastructure/directstream/range_characterization_test.go`),
  the video core's event sequence (`infrastructure/videocore/videocore_characterization_test.go`),
  the Matroska parser on the fixture files (`infrastructure/matroska/fixtures_characterization_test.go`)
  and the playlist episodes route (`internal/host/playlist_episodes_characterization_test.go`), #235;
- the viewer sessions through the routes: the debrid start and cancel, the per-device manual
  tracking and sync-current-progress, "Now watching" and the session events each device hears
  (`internal/host/playback_sessions_characterization_test.go`); the mediastream routes without
  ffmpeg (`internal/host/mediastream_characterization_test.go`, which empties the database's
  mediastream settings cache, a package variable, before and after); every native player event
  (`infrastructure/nativeplayer/nativeplayer_characterization_test.go`), #240.
- the stream start paths the first golden doesn't walk, before step S-15 (e) turned the start into
  the state machine of plan §4.6 bis (#266): the download progress, a release picked by hand with a
  known, pending, missing or unreadable file list, the language wait giving up or not, the
  built-in player, the start-failed notifier, superseded and ended starts, the plugin hooks and
  cancels (`application/debridstream/start_flow_characterization_test.go`); and the start through
  the routes with what it leaves in "Now watching" after the route answered: failed direct and
  relayed starts, the built-in player's late failure, ready, cancels
  (`internal/host/playback_start_flow_characterization_test.go`). The playback routes golden
  (`playback_routes_characterization_test.go`) used to depend on the process-wide local files
  cache that earlier tests of the package fill, so with `-run` or `-count` its play route
  answered "record not found"; it now sets that cache itself.

The start's states themselves are tested without network: every pair of states and the
download-progress rule in `internal/modules/playback/domain/startstream_test.go`, the waits of the
start policy (hours of waiting checked in microseconds) in `startpolicy_test.go`, and the states
each path of the real start goes through in `application/debridstream/start_run_test.go`.

## The AniList cache and the collection it returns (#181)

The AniList cache layer (`internal/catalog/anilistcache/cachelayer.go`, was
`internal/platforms/shared_platform/cachelayer.go`) used to walk a
fetched collection in a background goroutine (to track which media are in it) while the AniList
platform was already changing that collection (merging custom sources, removing custom lists and
novels): a data race on every list refresh. It now reads the ids before returning. Rule for that
code: a goroutine started by the cache layer never keeps a reference to a value it returns.
Regression test: `TestCacheLayerCollectionTrackingIsDoneBeforeReturning`.

## The AniList rate-limit warning (#195)

Every AniList request that gets a "rate limited" answer calls `notifyAniListRateLimit`
(then `internal/api/anilist/client.go`, now `internal/catalog/anilistapi`). The time of the last
warning toast was a plain package variable read and written by all of them: a data race when
several requests were limited at once. It is now an atomic value on the `Transport`, claimed with
compare-and-swap (`Transport.claimRateLimitWarning`). Regression test:
`TestRateLimitWarningIsClaimedOncePer10Seconds` (in `internal/catalog/anilistapi`), which runs the
notification from 16 goroutines under `-race`.

## Playlists without a desktop media player (#10)

`TestPlaylistManagerPlayEpisodeNextWithoutCurrentEpisode` and `TestPlaylistManagerPlayEpisodePrevious`
used to panic now and then (more often on the CI runner) with a nil `*mediaplayer.Repository` in
`PlaybackManager.Cancel`.

- **Cause:** `PlaybackManager.SetMediaPlayerRepository` stored the repository from a goroutine. The
  playlist manager calls `Cancel()` before every episode, and `Cancel` dereferenced the repository
  without a nil check. A test that played an episode right after building the playback manager lost the
  race now and then.
- **Real servers too:** the media player repository only exists when the settings have a media player
  section, and it was set asynchronously after start-up or a settings change, so a playlist could hit the
  same panic.
- **Fix:** `SetMediaPlayerRepository` stores the repository (and its event subscriber) before it returns;
  only the event listener runs in a goroutine. Every method that drives the desktop media player
  (`Cancel`, `Pause`, `Resume`, `SeekTo`, `PullStatus`, `AppendToMediaPlayer`, `StartPlayingUsingMediaPlayer`,
  the streaming methods, `PlayNextEpisode`) returns `ErrNoMediaPlayer` when there is no repository instead
  of panicking. Playlists keep working with the native player and stream playback; local files that need
  the desktop player stop the playlist with "Failed to start playing local file".
- **Data races in the playlist manager:** with the panic gone, `go test -race -count=200` still found
  races: the playlist goroutine, `StopPlaylist` and the client event listener read and wrote the current
  playlist, episode, client id and cancel function without a lock, and the playlist goroutine read
  `m.ctx` on every loop (so it could wait on a newer playlist's context). That state now goes through
  small locked getters and setters (`stateMu`), and the goroutine keeps its own context.
  `markCurrentAsCompleted` no longer calls `m.mu.Unlock()` when no playlist is active (it unlocked a
  mutex its caller held or didn't hold). The test `FakePlatform` records update calls under a mutex.
- **Tests:** `TestPlaybackManagerWithoutMediaPlayerReturnsErrorInsteadOfPanicking`,
  `TestPlaybackManagerSetMediaPlayerRepositoryIsVisibleImmediately` and
  `TestPlaylistManagerPlayEpisodeWithoutMediaPlayer` (which panics on the old code every time).
  `TestPlaylistManagerPlayEpisodePrevious` is no longer on the known-failing list. The playlist tests
  read the manager's state through the same locked getters, and
  `go test -race -count=200 ./internal/playlist/` passes (the package is
  `internal/modules/playback/application/playlist` since S-15 (d)).

## Anime with missing details (#316)

A media can arrive without its optional AniList fields: a hand-made request (`media: {id: 21}`), a
plugin that builds its own media, a custom source. Code that dereferenced one of those fields
panicked; the panic was recovered, so the symptom was missing data, not a crash.

- **Torrent search previews:** every preview built its episode with `entries.NewEpisode`, which read
  `*media.Format` to tell a movie apart. With no format, each preview panicked and was dropped: the
  search answered with torrents but no previews. `NewEpisode` and `NewSimpleEpisode` now use
  `BaseAnime.IsMovie()`, so a missing format counts as "not a movie" (the result for real AniList data
  doesn't change).
- **Episode list for downloading and streaming:** `NewEntryDownloadInfo` (also called for plugins)
  dereferenced the media's status three times. A missing status now counts as released and not
  finished: the episodes are listed, no batch is offered, the schedule isn't flagged as inaccurate.
- **Streaming section of the library:** `HydrateStreamCollection` skipped a watched anime without a
  status in its "next episode" pass but dereferenced the status in its "anime" pass, dropping the whole
  section. Both passes now skip it.
- **Tests (each fails before the fix):** `TestSearchAnimePreviewsWithMediaOnlyID`
  (`internal/torrents/torrent`), `TestNewEpisodeWithMediaOnlyID` and
  `TestNewEntryDownloadInfoWithoutMediaStatus` (`internal/library/entries`),
  `TestHydrateStreamCollectionSkipsMediaWithoutStatus` (`internal/torrentstream`).
- **Checked and already safe:** the search query itself (status, format, isAdult, start date), the
  debrid and torrent streaming file previews (they only use the nil-safe episode count), and
  auto-select's identity checks (format, dates, status, episodes are all guarded).

## Plugin tests run offline (#164)

The plugin tests of the extension repository (`internal/modules/extensions/application/extensionrepo`, `internal/extension_repo` until S-18b: `goja_plugin_test.go`, `goja_plugin_system_test.go`)
run in CI like every other test. Until #164, 31 of them skipped themselves: `InitTestPlugin`
asked `testutil.NewTestEnv` for the AniList flag, and any flag makes it read `test/config.toml`,
which is kept out of git. They never needed that config.

- **No network.** AniList answers come from `pluginTestAnilistClient` and metadata from
  `pluginTestMetadataProvider` (`plugin_fakes_test.go`, in memory); `ctx.fetch` and `fetch` go to
  `httptest` servers, and `$anilist.customQuery` goes to one through the test's own
  `anilist.Transport` (`UseCustomAPI`, given to the plugin context as `AnilistTransport`; the
  app has one process-wide transport, created in `core.NewApp`). Checked by running the package in a
  network namespace with only loopback (`unshare -rn`, then `ip link set lo up`): no request
  leaves the machine.
- **A plugin's `ctx.fetch` needs allowed domains** (`Allow.NetworkAccess.AllowedDomains`), even
  for a local test server; without them the request is refused.
- **Async hooks finish after the call that fired them**: `GetAnime` returns before an
  `async` `onGetAnime` hook's `await` resolves, so wait for its effect with `require.Eventually`.
- **Removed:** `TestGojaPluginMpv` and `TestGojaPluginPlaybackEvents` drove a real `mpv`
  with a sample video; `ctx.mpv` and `ctx.playback` are parked with the desktop media players (#143).

## The plugin API before it moved into the extensions module (S-18b (b))

The plugin API (`internal/plugin`, now `internal/modules/extensions/application/plugin`, with
`plugin/ui` and `plugin/prompt`; the `plugin/...` test paths below are relative to
`internal/modules/extensions/application/`) lost its package variables when it moved. Golden
files recorded on `main` before the move lock what a plugin sees; rewrite them only on purpose
with `-update-golden`:

- `extensionrepo/plugin_api_characterization_test.go`: every global of a plugin with all
  permissions in its loader, its UI and its hook runtimes, and the UI context object
  (`testdata/plugin_api_surface.golden`); what every tray component constructor returns or
  throws (`plugin_ui_components.golden`); the `plugin_data` row `$storage` writes and that
  removing the plugin's data deletes it (`plugin_storage_rows.golden`).
- `plugin/tables_characterization_test.go` (cron macros, the settings roots a plugin sees) and
  `plugin/ui/tables_characterization_test.go` (every component's props and validation, the
  webview slots, what the DOM sanitizer refuses): the tables that became functions.

There is no shared plugin app context any more: `InitTestPlugin` builds one per plugin (extra
modules in `TestPluginOptions.Modules`, set before the test's database, AniList platform and
websocket events), with the module's `sqlite.PluginDataStore` for `$storage`. Tests used to write
into the global one, so a module one test set stayed for the next. `TestPluginModulesArePassedOnFieldByField`
(`internal/host`) checks that every module core gives the plugin API reaches the module.

## The JavaScript runtime and the extension bank before they moved (S-18b (c))

The JavaScript runtime (`internal/goja`, now `internal/modules/extensions/application/gojaruntime`
and `.../gojabindings`) lost its package variables when it moved, and the extension bank became an
interface whose notices go through the event bus (`.../application/bank`). Golden files recorded
on `main` before lock what extensions and the bank's users see; rewrite them only on purpose
(`-update-runtime-goldens`, `-update-bank-golden`):

- `gojabindings/runtime_characterization_test.go`: which URLs `fetch` allows for each kind of
  allowed-domain list, with the domains every extension may reach
  (`testdata/fetch_allowed_domains.golden`); what a request looks like to the server with and
  without the Cloudflare bypass (`fetch_requests.golden`: method, every header, body; a local
  server, no network); how `$scannerUtils` cleans search queries (`sanitize_for_search.golden`);
  the JavaScript names of Go fields (`go_to_js_names.golden`).
  `TestSanitizeForSearchMatchesTheOldPatterns` (and the fuzz target
  `FuzzSanitizeForSearchMatchesTheOldPatterns`) compare the loops that replaced the two regular
  expressions with those expressions.
- `contracts/bank_characterization_test.go` (an external test package): what the bank holds after
  each change and whether each subscriber has a pending "added", "removed" or "custom sources
  changed" notice (`testdata/bank_notifications.golden`). Only whether a notice is pending is
  locked, not how many: listeners read the bank again on a notice, and the bus keeps only the
  latest unread one. Only its helpers at the end know how a bank is built and subscribed to.

A test that needs a bank builds one with `bank.NewStandalone()` (its own bus); the metadata
provider's test helper takes one. Code that subscribes to the bank asks only for the notices it
reads and must end its loop when a channel closes (the bus closes on shutdown):
`TestRepositoryStopsListeningWhenTheBusCloses` (`internal/torrents/torrent`) fails if the
torrent repository's listener keeps selecting on closed channels, and
`TestExtensionBankNoticesGoThroughTheServerBus` (`internal/host`) checks that core shares the
module's bank and that the modules get the bus it publishes on.

## The hook manager is passed in (S-18b (d))

Since S-18b (d) the extensions module creates the server's hook manager and core passes it to
everything that triggers a hook (options field `HookManager`, or a first parameter such as
`GetScheduleItems(hooks, …)`); there is no `hook.GlobalHookManager` any more. **A test gives the
code under test its own manager** (`hook.NewHookManager(...)`) and binds its handlers there:
`HookManager: hm` in the options, `repo.hooks = hm` on a struct built by hand in the same
package, or the plugin's own manager (`p.appContext.HookManager()`, `env.hooks()` in the leak
tests). There is no package-level manager to fall back to (S-18b (e)): code built without one
triggers its hooks on none (`hook.OrNone`, nothing runs), so a test that listens must pass its
manager. `InitTestPlugin` (`goja_plugin_test.go`) gives the plugin's app context and the AniList
platform it builds the test's own manager (`TestInitTestPluginPlatformHooksReachThePlugin`), and
a plugin app context built without one gets its own on first use.

Golden files recorded on `main` before the change lock which hooks run, in which order and with
which events (`internal/modules/extensions/contracts/hook/hooktest` records every hook of a manager; `UPDATE_HOOK_GOLDEN=1`
rewrites them, only on purpose):

- `internal/library/entries/hooks_characterization_test.go`: the entries (an entry in and out of
  the collection, one answered by a hook, the library collection, missing and upcoming episodes,
  the episode collection, the library data); the episode metadata hooks run from one goroutine
  per episode, so their runs are sorted (`Recorder.Text(unordered...)`);
- `internal/catalog/anilist_platform`, `internal/modules/library/infrastructure/localplatform`:
  the collections (fresh, cached, refreshed), `GetAnime` and the entry updates;
- `internal/torrents/torrent`: a search and the cached repeat; `internal/catalog/anime`: the
  schedule; `internal/modules/releases/application/matching`: the matcher and the hydrator;
- `internal/modules/extensions/application/extensionrepo/hooks_dispatch_characterization_test.go`:
  what plugins see (Go and JavaScript handlers of two plugins in order, the event as JSON in
  JavaScript, a change seen by the next handler, `preventDefault`, no calls after an unload).

`TestServerCodeAlwaysPassesTheHookManager` (the extensions module's `contracts/hook`) reads the
server's source (not the tests and test helpers) and fails when a struct with a `HookManager`
field is built without it or when a function that takes the manager gets a literal `nil`:
forgetting to pass it would silently stop the hooks from reaching plugins (the constructor
without a manager, `NewAnilistPlatform`, is gone since S-18b (e)).
`TestHookManagerIsTheExtensionsModules` (`internal/host`) checks that core keeps the module's
manager and that pieces core builds trigger their hooks on it. `BenchmarkManagerTrigger`
(`contracts/hook`) and `BenchmarkPluginHookDispatch` (the extension repository) measure a trigger.

## Plugin reloads leave nothing running (#271)

Loading and unloading a plugin left about 16 goroutines behind, and a plugin whose init failed
about 9 more, with the JavaScript VMs some of them held: a goroutine per runtime for `fetch` and
for ChromeDP waiting on channels nothing closed, the goroutine waiting for the plugin's UI, and
everything a failed plugin had started (its scheduler, UI, timers, hook pool and hooks). Now the
count goes back to where it was. The tests count goroutines and freed objects with
`internal/testutil/leakcheck`:

- `leakcheck.Baseline(t)` takes the goroutine count once it stops going down (goroutines that
  earlier tests left ending are not counted); `leakcheck.Goroutines(t, base+n)` waits, with a
  deadline, until at most that many run, and prints the ones still running when it fails.
- `leakcheck.Track(obj, &counter)` counts `obj` once the garbage collector frees it, and
  `leakcheck.Collected(t, &counter, want)` waits for it: a goroutine that still references a
  plugin or a VM keeps it alive.
- Set up the test environment once and load the plugin in a loop (`newPluginLeakEnv` in
  `goja_plugin_leak_test.go`): `InitTestPlugin` opens a new database each time, whose goroutines
  would count as leaks. The fake websocket manager closes a subscription on unsubscribe, like the
  real one, or the UI's event goroutine would count too.
- What runs for a plugin and what stops it on unload: the hook pool runtimes and the UI runtime
  (no goroutine of their own; a `fetch` or ChromeDP call has one only while it runs); the UI
  scheduler (stopped with the UI, or directly when the plugin failed before it had one); timers,
  intervals, `ctx.jobs`, cron, state and event subscriptions, `ctx.fetch` (the UI context's
  cleanup); `$store.watch` (`Store.Stop`, and a new watch of the same key stops the old one);
  `$storage.watch` (`Storage.Stop`); `ctx.videoCore` listeners (when the scheduler stops); the
  client event goroutine (closed by the websocket manager on unsubscribe); the goroutine waiting
  for the UI (closed by `ClearInterrupt`).

Tests: `gojabindings/{fetch,chromedp}_leak_test.go`, `hook/hook_leak_test.go`,
`plugin/{store,videocore}_leak_test.go`, `extensionrepo/goja_plugin_leak_test.go`.

## Plugin reloads: each load owns its state, late results are dropped (#285)

Follow-ups of #271, found while fixing it. The rules for code that a plugin or extension runs:

- **A result is applied on the runtime's owner, and dropped after unload.** `ctx.chromeDP` in the
  plugin UI now runs its promise callbacks as jobs of the UI scheduler
  (`NewChromeDPWithScheduler`) and drops the ones that arrive after `Close`; before, they went to a
  channel nothing read (the promises never settled), and a late one panicked on the closed
  channel. Tests: `plugin/ui/chromedp_test.go` (the scrape is given a timeout that has already
  passed, so it fails at once without a browser), `gojabindings/chromedp_close_test.go`.
- **Each load of an extension owns its runtime pool.** `Manager.NewPrivatePool` always creates the
  load's pool; `DeletePool(id, pool)` closes it and unregisters it only if it is still the current
  one; plugin hooks run on their own load's pool (`Pool.Run`, `TestPluginHooksRunOnTheirOwnLoadsRuntimes`). Extension providers delete their
  pool on unload, and `reloadExtension` no longer deletes it by ID in a goroutine. Tests:
  `TestProviderReloadRunsTheNewCode`, `TestPluginLateUnloadKeepsTheNextLoad`
  (`extensionrepo/goja_reload_pool_test.go`), `TestDeletePoolKeepsTheNextLoadsPool`.
- **`$storage` state belongs to one load** (its `*extension.Extension`), not to the plugin ID, and
  its watcher list is changed under one lock (two watches at once lost one). An unload closes the
  runtime pool before the storage, and a runtime of a stopped load (a late hook) gets a stopped
  state that is not registered (it would never be stopped). Tests:
  `plugin/storage_reload_test.go`, `plugin/storage_watch_race_test.go` (`-race`),
  `plugin/storage_after_stop_test.go`, `TestPluginLateHookRuntimeAfterUnloadLeavesNoStorageBehind`.
- **Send and close of a listener channel go through the same lock** (`ctx.videoCore` listeners,
  `$storage` watchers, the fake websocket manager): checking a closed flag and then sending
  without the lock races with the close. A replaced `ctx.videoCore` listener is closed.
  Tests: `plugin/videocore_listener_race_test.go`, `events/websocket_mock_test.go`.
- **A panic while loading a plugin is a failed load**: `NewGojaPlugin` returns an error.
  Test: `extensionrepo/goja_plugin_panic_test.go`.

## Custom sources during an extension reload (#72)

`TestWatchPartyCustomSourceTranslation` failed now and then in the race detector job (about 1 run
in 11 with `go test -race -count=500`): the watch party kept the peer's media id because the custom
source manager didn't find an extension that was installed.

- **Cause:** on every custom source change the manager emptied its lookup maps (`Clear()`) and then
  filled them again, so a lookup in between missed installed extensions. In the test, `bank.Set`
  notifies from a goroutine, which can run after `NewManager` has subscribed and trigger that
  reload while the test looks up the extension. A real server opens the same window on every
  extension reload (watch party ids, saved custom source entries, "not found" media).
- **Fix:** a reload builds a new list and swaps it in at once (`atomic.Pointer`); lookups always
  see a whole list, old or new. Pattern: **don't empty a shared lookup and refill it** while
  others read it; build the new one aside and swap it in. (Clearing in place is fine for a cache,
  where a miss only costs a refetch, as in #58; it isn't for a list of what is installed.)
- **Bank notifications** (`internal/modules/extensions/contracts/bank.go` then; since S-18b (c)
  the bank is `internal/modules/extensions/application/bank` and its notices go through the event
  bus, whose delivery rules cover all three points below):
  - `Set` and `Delete` notified from a goroutine, which could run after a newer subscriber had
    joined: that subscriber was told about a change it had already seen and reloaded for nothing.
    That is what started the reload in the watch party test, and it also made
    `TestSearchAnimeAppliesSearchHookBeforeCaching` / `TestSearchAnimeFreshUpdatesCache` fail
    now and then (the torrent repository dropped its search cache between two searches, so the
    provider was asked twice). Subscribers are now notified before `Set`/`Delete` return, so only
    the subscribers present at the change hear about it. **Pattern:** a test that builds a bank and
    then a listener must not get notifications for changes made before the listener existed.
  - `Unsubscribe` closed a subscriber's channels under a different lock than the one senders
    hold, so a pending notification could `panic: send on closed channel`.
  - Sends blocked once a buffer of 100 was full, which happened for the custom source manager
    (it never reads "added"/"removed"), so it stopped hearing about changes.
  Channels are now closed under the senders' lock, and sends never block (a signal already
  waiting means listeners will read the bank again anyway).
- **Tests:** `TestManagerLookupsDuringReloadNeverMiss` (customsource) and
  `TestBankNotifiesOnlyCurrentSubscribers`, `TestBankUnsubscribeWithFullBuffersDoesNotPanic`,
  `TestBankNotifiesCustomSourceChangesAfterManyChanges` (now in `application/bank`) fail on the old code every
  time; `go test -race -count=500 -run TestWatchPartyCustomSourceTranslation ./internal/nakama/` (Nakama
  is parked since S-16c (b); that test is under the tag `before-parking`)
  and `go test -cpu=1,2,4 -count=300 ./internal/torrents/torrent/` pass.

## SQLite "disk I/O error (5898)" under load (#162)

Under heavy parallel test load, saves through `internal/database/db` took over a second and
logged `disk I/O error (5898)` (`SQLITE_IOERR_DELETE_NOENT`); `internal/playlist` and
`TestAppSettingsPatchSavesSecondaryRoots` / `TestAppSettingsSetPathSavesSecondaryRoot`
(`internal/plugin`) then failed with "Condition never satisfied".

- **Cause:** `seanime.db` was opened with mattn-style options (`_journal_mode=WAL`,
  `_busy_timeout=30000`, `_synchronous=NORMAL`, …) that the glebarez/modernc driver ignores; it
  only reads `_pragma=`. So the database ran in rollback-journal mode (DELETE) with
  synchronous=FULL: every save created, fsynced and deleted a `-journal` file, which is slow on a
  busy disk and longer than the tests' 1 s wait. The 5898 itself came after that: the test had
  ended, `t.TempDir()` was removed under a save still running in the background (the playlist
  saves from a goroutine), and SQLite found its `-journal` already gone when it went to delete it.
- **Fix:** the options are passed as `_pragma=busy_timeout(30000)`, `_pragma=journal_mode(WAL)`,
  `_pragma=synchronous(NORMAL)` (`dsnPragmas` in `db.go`, like `profiles.db`), and
  `TestEnv.NewDatabase` closes the database in `t.Cleanup` before the temp dir is removed and
  waits (up to 10 s) for a connection still in use to be given back: `sql.DB.Close` alone
  doesn't wait for it. Tests: `TestNewDatabaseAppliesOpenOptions` checks the pragmas on every
  pooled connection; `TestNewDatabaseCleanupWaitsForRunningSave` (`internal/testutil`) checks
  that a save running when the test ends finishes before the folder is removed.
- **Pattern:** with this driver, only `_pragma=name(value)` options work; check new ones with a
  `PRAGMA name` query in a test.
- **Numbers** (36 processes of `internal/playlist` and 36 of `internal/plugin` tests in parallel,
  `-cpu` 1/2/4/8, four `dd … conv=fsync` writers on the same disk): before, 31 of 72 runs failed
  and 162 `disk I/O error (5898)` lines were logged, in 11 min 49 s; after, 0 of 72 failed and
  none were logged, in 1 min 2 s.

## Seeking in a direct stream under load (#199)

With the disk busy, `TestUrlStreamGetStreamHandlerServesFullAndOpenEndedRanges`
(`internal/modules/playback/infrastructure/directstream`) sometimes waited more than 5 s for the headers of an open-ended Range
request (`bytes=200000-`): on a TV, a seek that stalls.

- **Cause:** every direct-stream request opens a reader on the stream's file cache
  (`internal/util/http/filestream.go`). The request before it, once it had copied its part from
  the debrid service, flushed the whole cache file to disk (`fsync`) while holding the cache's
  lock, and opening the new reader waited for that lock. An fsync takes seconds when the disk is
  busy; the cache is a temporary file read back through the same open file, so the flush bought
  nothing.
- **Fix:** no fsync. Test `TestNewReaderDoesNotWaitForTheDiskFlushOfAFinishedWrite` makes the
  flush block (a `cacheFile` whose `Sync` waits) and fails on the old code: opening the reader
  waits for it.
- **Numbers** (this machine, eight `dd` writers on the same disk, 20 runs of the test with the
  cache on that disk): before, the slowest runs took 2.3 s, 3.2 s and 5.5 s; after, every run took
  under 10 ms. `BenchmarkFileStreamWriteAndRead` (copy 4 MiB into the cache, read it back through
  a new reader): 17–20 ms before and 0.8 ms after with the cache on disk, 1.4 ms and 1.0 ms on
  tmpfs; the same allocations.

## The last speed of a watched download (#236)

`TestDownloaderProgressReadsDontRaceWithTheDownload` (`internal/plugin`) hung once for 10 minutes
in a full run.

- **Cause:** a finished download sets its status and then cancels its watchers; a watcher loops
  on a 1-second ticker and that cancel, and only the cancel branch reset the speed to 0 before the
  last update. When the tick came first, the plugin's last update kept the old speed. The test
  then failed an assertion **inside a job of the plugin runtime's scheduler**: `require` stops the
  goroutine it runs on, so the scheduler's goroutine ended, the job's result never came and the
  test waited until the timeout.
- **Fix:** the ticker branch resets the speed of a finished download too. Test
  `TestDownloaderWatchOfAFinishedDownloadReportsNoSpeed` watches a download that already finished
  (only the ticker branch runs) and fails on the old code every time.
- **Pattern:** in a test, never call `require`/`t.FailNow` inside `scheduler.Schedule` (or any
  goroutine but the test's): read the values in the job and assert after it.

## The transcoder after a failure or a settings save (#244, #246, #247)

Tests in `internal/modules/playback/infrastructure/transcoder` and its `cassette` package. They
run a missing ffmpeg/ffprobe or small shell scripts in their place, never the real tools.

- **A failure must wake everyone who waits** (#244): the requests for a local file wait for its
  first keyframes, read by ffprobe in a goroutine. When ffprobe couldn't start (or read nothing
  and the duration fallback failed too), the goroutine returned without waking them, and the
  stuck index stayed cached: the request and every later one for the file waited forever. Now
  the index is released with the error (once, `KeyframeIndex.release`), removed from the cache
  (the next request tries again), and the request answers the error. Tests
  `TestTranscodeRequestFailsWhenFfprobeCannotStart` and
  `TestTranscodeRequestFailsWhenNoKeyframeAndNoDuration` time out on the old code. ffprobe is
  also reaped now (`cmd.Wait`), and `keyframes.json` is written from a copy taken under the
  index's lock: marshalling the index itself copied its wait group while requests waited on it,
  a data race `TestTranscodeRequestReadsTheKeyframes` finds with `-race` on the old code.
- **Read shared state after taking the lock that orders the writers** (#246): a settings save,
  a transcode request and a stream shutdown all restart the transcoder, one at a time (`initMu`).
  The request read the settings before waiting for its turn, so it could wait while a save of B
  restarted the transcoder and then restart it again with the old A. `initializeTranscoder`
  reads the settings itself, under `initMu`. `TestTranscoderRestartUsesTheSettingsSavedWhileItWaited`
  orders the steps with a hook and channels (`beforeTranscoderRestart`, no sleeps) and fails on
  the old code.
- **A destroyed object must refuse new work** (#247): each request keeps the transcoder it
  started with, and a settings save or a stream shutdown can destroy it meanwhile. Nothing marked
  it destroyed, so the request could create a new session in it, or a new encoding pipeline in a
  destroyed session, and start an ffmpeg nobody would stop (the transcoder's tracker is stopped).
  Now `Destroy` sets a flag under the lock that guards creating sessions (and pipelines), and they
  return `ErrDestroyed`: the request answers an error and the player's next request uses the
  current transcoder. `TestDestroyedTranscoderStartsNoSession` and
  `TestDestroyedSessionStartsNoEncoder` (`cassette/destroy_test.go`, a fake ffmpeg that leaves a
  file behind) fail on the old code. The keyframe extraction writes `keyframes.json` after it has
  released the requests: a test that removes its folder waits for that file first
  (`waitKeyframesSaved`).

## A stuck ffprobe and going back to a file in the transcoder (#251, #249)

Tests in `internal/modules/playback/infrastructure/transcoder/cassette`
(`ffprobe_failure_test.go`, `file_switch_test.go`). Shell scripts stand in for ffprobe and ffmpeg; the steps are ordered with a named pipe (`mkfifo`) that the fake ffprobe reads, files it
writes and channels, never sleeps.

- **Every external process needs a way to be stopped** (#251): the keyframe ffprobe had no
  context, so a hung one (a network drive that stopped answering) was never stopped, not even by
  `Destroy`, and the requests waiting for it didn't watch their own context. ffprobe now runs with
  the transcoder's context (cancelled by `Destroy` with `ErrDestroyed`) and a stall timeout (no
  output for two minutes; `keyframeCache.stallTimeout`, shortened by the test), and the requests
  wait with theirs. `TestDestroyKillsAStuckFfprobe`, `TestStalledFfprobeTimesOut` and
  `TestRequestStopsWaitingForKeyframesWhenThePlayerLeaves` wait forever on the old code (they fail
  at their 10 s deadline).
- **A process's exit status is part of its output** (#251): ffprobe's exit error was discarded,
  so a read cut short mid-file was marked complete and saved. A failure after the first
  keyframes left an incomplete index cached (an open playlist that never grew). Now the error is
  returned, the index is forgotten, and a session whose index failed answers that error and is
  dropped. `TestFfprobeFailingMidFileIsRetriedNotSavedAsComplete` (a fake ffprobe that fails the
  first time and works the second, so it also checks the retry) and
  `TestFfprobeFailingAfterTheFirstKeyframesAnswersAnError` fail on the old code.
  `TestFailedSessionDoesNotForgetANewerOne` locks the `CompareAndDelete` in `getSession`: it fails
  if that line deletes the file's session unconditionally.
- **Forget a failure before you announce it** (#265): the failed index was removed from the cache
  only after its waiters were woken with the error, so a request asking again at once got the
  same error from the cache instead of a new read. The retry test above failed about once in a
  hundred runs on one CPU (`taskset -c 0`, `-test.cpu 1,2`) and once in CI.
  `TestRetryRightAfterAFailedKeyframeReadReadsAgain` holds the extraction right after it woke
  its waiters (`keyframeCache.afterFailure`, a test seam) while the woken request asks again; it
  fails every time on the old order. The index is now removed first.
- **Drop what you stop, if it can't be restarted** (#249): when a client switched from file A to
  file B, the tracker stopped A's session, which cancelled its pipelines' contexts for good but
  left them in the session. Back on A (before the session's 4-hour destruction), the requests got
  those pipelines, and every segment not encoded yet failed with "governor denied slot: context
  canceled". `Session.Kill` now drops the pipelines (the next request creates new ones, which
  reclaim the segments on disk), and it and the tracker's idle reapers stop them after releasing
  `videosMu`/`audiosMu` (`Pipeline.Kill` waits for ffmpeg to exit).
  `TestGoingBackToAFileServesItsSegmentsAgain` switches A → B → A with a fake ffmpeg that writes
  and lists two segments and then waits like the real one; it fails on the old code with that
  error, for video and audio.

## Concurrent segment requests, half-written segments and cut-off files in the transcoder (#254, #255, #258)

Tests in `internal/modules/playback/infrastructure/transcoder/cassette`
(`segment_race_test.go`, `partial_segment_test.go`, `ffprobe_truncated_test.go`, `seek_wait_test.go`). Shell scripts
stand in for ffprobe and ffmpeg; the steps are ordered with a named pipe, files the scripts write
and channels, never sleeps.

- **A field every request writes needs a lock** (#254): each segment request replaced the
  pipeline's kill channel without a lock while other requests of the same pipeline read it.
  `TestSegmentRequestsAtTheSameTimeDoNotRace` sends eight requests to one pipeline at once; it
  fails under `-race` on the old code. The channel is now guarded by `headsMu` (which
  `killHeadLocked` already holds when it closes it) and only replaced once a kill closed it, so
  every waiting request hears about a kill.
- **A file on disk is not proof that the process finished it** (#255): ffmpeg writes each segment
  straight to its final name, and a new pipeline took every segment file on disk as ready. The
  fake ffmpeg lists two segments and leaves a third half-written, like a real one stopped
  mid-segment. `TestHalfWrittenSegmentOfAKilledEncoderIsNotReused` stops the session and checks
  that the new pipeline reuses the two finished segments, not the third, and encodes it again; it
  fails on the old code (the player got the half-written file). Now the reaper removes the files
  a head didn't finish once its ffmpeg has exited.
- **Drop-then-stop leaves a window** (#255): a pipeline is dropped under the session's lock and
  stopped after it. `TestNewPipelineDoesNotReuseAStoppingEncodersUnfinishedSegment` keeps the old
  ffmpeg's stop open (a child of the fake holds its stderr until the test writes to a named pipe)
  while a request creates a new pipeline; it fails if the new pipeline takes the old one's
  half-written segment as ready.
- **Two processes must never share a file** (#255, second review): encoder numbers restarted at
  0 in every pipeline, so a pipeline made while an older one of the same quality was still
  stopping wrote, reused and could have its files deleted under the same names. Each pipeline now
  has a generation (a session-wide counter, never reused) and its session's random id in its file
  names (`segment-<q>-s<id>-g<gen>-<eid>-N.ts`), and a new pipeline
  reuses only the segments an ffmpeg listed as finished (`Session.finished`, recorded when the
  segment list says so), never a file just because it is on disk. `TestOverlappingStopsNeverShareSegmentFiles`
  (A stuck stopping, B made and dropped, then C) fails on the code before that (C served A's
  half-written segment): C encodes it itself, and A's reaper, once it runs, deletes none of C's
  files. The session id is there because sessions of the same file share its folder (third
  review): `TestNewSessionOfTheSameFileSharesNoFileWithAStuckOldOne` drops a session whose 480p
  stop is stuck (like a failed one, without removing the folder) and makes a new one; with only
  the generation, the new session's first files had the old one's names and the old reaper
  deleted them (the test fails that way). `TestGivingUpOnAStuckStopReusesNothingItLeft` shortens `Settings.previousStopLimit` (zero
  means 5 s) so the new pipeline gives up waiting for the stuck one: it encodes on its own, the
  stuck encoder's reaper later deletes none of its files, and the next pipeline (whose previous
  one stopped cleanly) doesn't take the stuck encoder's half-written segment as ready; that last
  step fails on the code before the generations.
- **A wait for another process needs a limit and the request's context** (#255, review): a
  stopped ffmpeg whose stop never ends (a hung disk, a child holding its stderr) made every new
  pipeline of the session wait for it forever. `TestStuckEncoderStopBlocksOnlyItsOwnPipeline`
  keeps such a stop open (and makes the ffmpeg `WaitDelay` an hour so it really never ends) and
  checks that other qualities and audio tracks work at once and that a new request of the same
  quality returns when its 200 ms context ends; it fails on the first version of the fix (the
  720p request blocked behind the stuck 480p stop). Only the next pipeline of the same quality or
  track waits (`Pipeline.previousDone`), with the request's context and at most `Settings.previousStopLimit`
  (5 s): since the names are unique, the wait only avoids two encoders of one quality at once.
  That limit is one deadline per pipeline, set when it is made, not a timer per request (third
  review): with a timer per request, each request's own deadline came first, so a player retrying
  with timeouts shorter than the limit never got the quality back, and audio (no prefetch) never
  did. `TestShortRetriesRecoverAfterTheStuckEncoderLimit` retries video and audio with requests
  shorter than the limit and expects one to succeed once it has passed; it fails on the code
  before (for video and for audio).
  ffmpeg runs with `cmd.WaitDelay` (5 s).
- **"q" makes ffmpeg finish early, not cleanly** (#255, third review; it predates this PR): a
  head told to quit (its context cancelled by a seek far away before it had a process, or by a
  stop) gets "q", and ffmpeg then closes the segment it is writing early and lists it like a
  complete one; it was served and recorded as finished. `TestSegmentCutShortByQuitIsNotTrusted`
  uses a fake ffmpeg that lists a "cut" segment only after "q"; it fails on the code before.
  `readSegments` now trusts nothing listed after the head's context was cancelled, and a head
  cancelled before it registered kills its own ffmpeg.
- **A head that never ran must free its slot** (#255, final review): a head cancelled by a seek
  while its ffmpeg was starting (the branch above), or whose ffmpeg, folder or pipes could not be
  made, kept its slot as `{segment, end, cmd: nil}`; `isScheduled` then took the range as being
  encoded, and requests for it waited 30 s and failed. `TestHeadCancelledWhileStartingFreesItsSlot`
  cancels the head at the exact moment through the log line runHead writes before starting
  ffmpeg (a log writer that calls `killHeadLocked`), and `TestHeadWhoseFfmpegCantStartFreesItsSlot`
  uses an ffmpeg path that can't start; both fail on the code before. Every way out of `runHead`
  before the process is registered now frees the slot and cancels the head's context (a deferred
  cleanup).
- **A request must not wait on its own kill** (#262): the request that seeks far away kills the
  distant heads, and that kill closed the channel the request itself was about to wait on, so it
  failed at once and the player had to ask for the segment again. `TestFarSeekRequestWaitsForItsNewHead`
  plays segment 0, then asks for segment 150; its fake ffmpeg writes the new head's segments only
  once the test opens a named pipe, after the head said (through another named pipe) that it
  started. It fails on the code before (the request returned "context canceled" before the gate
  opened) and checks that a request already waiting on the killed head is still told to stop.
  `killDistantHeads` now makes the new kill channel under `headsMu` and the seeking request waits
  on it. `TestFarSeekPastAStartingHeadStartsItsOwn` puts a head whose ffmpeg is still starting
  (`cmd: nil`) over the segment sought: the kill left its slot, so the seeking request took the
  range as covered and waited 30 s; `killHeadLocked` now frees such a slot at once (the starting
  head sees its cancelled context and kills its own ffmpeg). It fails with only that change
  reverted.
- **A wait group is not a gate** (#255, second review): a head started from a prefetch goroutine
  could add itself to the pipeline's wait group after a stop had begun waiting on it (a data race
  that `-race` reported in the give-up test). `TestStopWhileAHeadStartsDoesNotRace` starts a head
  and a stop at once, 30 times; it fails under `-race` before the fix. A head now registers
  (`activeHeadsWg.Add`) under `headsMu` and only if the pipeline's context isn't cancelled;
  otherwise it kills its own ffmpeg.
- **"Stopped" means every process exited** (found when `TestStuckEncoderStopBlocksOnlyItsOwnPipeline`
  hung on CI, about 1 run in 100 with 4 CPUs): a head counted in `activeHeadsWg` only once its
  ffmpeg was registered, so a stop that came while the ffmpeg was starting closed the pipeline's
  `stopped` channel at once, while that ffmpeg still ran and held its governor slot. The next
  pipeline of the quality then stopped waiting for it, and with every slot taken its request
  waited for a slot without end: `Governor.Acquire` waited on the pipeline's context, not the
  request's. `TestStopWaitsForAnFfmpegStillStarting` holds `headsMu` from the "spawning ffmpeg"
  log line until the fake ffmpeg runs, then stops the pipeline: `stopped` must stay open until
  that ffmpeg exits (it fails on the code before). `TestSegmentRequestWaitingForAGovernorSlotEndsWithItsContext`
  takes every slot and expects a 200 ms request to return (it hung before). A head now counts in
  `activeHeadsWg` from the moment it takes its slot in the pipeline (under `headsMu`, only while
  the pipeline isn't stopped), and the governor wait ends with the request or the pipeline.
- **Signal everything first, then wait** (#255, second review): `Session.Kill` stopped its
  pipelines one after the other, waiting for each, so behind a stuck 480p stop the audio encoder
  was never stopped (its ffmpeg kept running and its governor slot). `TestStuckVideoStopStillStopsTheAudio`
  fails on the code before that. `Pipeline.Stop` signals and returns a channel; `Session.Kill`
  signals every pipeline before waiting and doesn't block its caller; the tracker no longer waits
  for a stop, and `Cassette.Destroy` destroys its sessions in parallel, each waiting at most
  `sessionStopLimit` (10 s) before it removes the files.
- **Exit 0 is not "read the whole file"** (#258): on a cut-off file real ffprobe prints the
  keyframes it could read, writes "File ended prematurely" to stderr and exits 0.
  `TestCutOffFileIsNotSavedAsFullyIndexed` fakes exactly that: the session still serves the
  keyframes read (the file plays as far as it goes) and nothing is saved; it fails on the old code
  (the partial index was saved). `TestCutOffFileIsReadAgainOnlyWhenItChanged` (review): the
  partial index stays in memory, a new session of the unchanged file reuses it without running
  ffprobe (a file mis-detected as cut off is not re-scanned every time, minutes on a network
  drive), and once the file's size or modification time changed ffprobe runs again and the full
  index is saved; it fails on the first version of the fix (ffprobe ran again every time). A read counts as cut short only when ffprobe
  reported an error and the last keyframe is also more than 30 s before the file's duration:
  `TestFfprobeErrorOnAFileReadToTheEndIsAccepted` locks that a harmless error on a file read to
  the end is still indexed. `TestCutOffFileWithOneKeyframeGetsTwoSecondKeyframes` (review): a
  cut-off file where ffprobe read a single keyframe still gets the 2 s keyframes made from the
  file's duration, as on main (not one segment for the whole file), and they are not saved; it
  fails on the first version of the fix.
- **Every process, not only the first** (#258): `TestDestroyKillsAStuckDurationFfprobe` hangs the
  second ffprobe (the duration call of the one-keyframe fallback) and destroys the transcoder; on
  the old code the request waited for that call's own 40 s timeout (the test fails at 10 s).
  `TestExtractionStoppedByDestroyIsNotLoggedAsAnError` reads the log: a stop by `Destroy` is
  logged at debug level, not as an error.

## A panic in a background goroutine of playback (#336)

`net/http` recovers a panic only in the goroutine that runs the handler. A panic in a goroutine
started anywhere else ends the whole process, so every goroutine of `internal/modules/playback`
that can panic (it reads untrusted files, calls back into other code, or runs a player loop) now
recovers with `util.HandlePanicInModuleThen` / `util.RecoverInModule`, and leaves its operation
in a clean failed state:

- **Transcoder** (`cassette`): the segment worker answers the error through its channel; a
  keyframe extraction or a session start that panics wakes its waiters with an error and is
  forgotten (the next request reads the file again); an encoder head gives back its governor slot
  and its place and stops its ffmpeg; a panicking segment-list reader or reaper still reaps ffmpeg
  and wakes the requests waiting on that head; the client tracker goes on with the next update.
  Finished or failed keyframe indexes drop their listeners.
- **Direct stream, media core, video core**: a stream whose load panics fails like a load error;
  the player event loops handle each event on its own, release the lock they hold, and go on; a
  panicking subtitle event stops only its subtitle stream; a panicking event callback misses that
  event only.
- **Playlist and debrid downloads**: the playlist stops with an error toast (only if it is still
  the current one, checked with the stop under the manager lock); a download fails, its caller
  hears it once and it can be started again.
- **No lock left held** (review): code that can panic while holding a lock releases it by defer,
  or through a helper that remembers it holds it (`playbackLock` in the direct stream), before the
  recovery takes it again. `TestNullStatusPayloadDoesNotJamThePlayer` sends `"payload": null` on a
  status event: before, the video core froze with its status lock held.

The tests inject a panic through test hooks kept as struct fields (`Settings.hooks` in the
transcoder, `BaseStream.subtitleEventHook`, `Coordinator.backendEventHook`; nil in production) or
through the test's own fakes, and check that the process survives, the caller gets an error
promptly, the next request works and no goroutine is left (`internal/testutil/leakcheck`). Each
fails on the code before (the test binary crashes, or the request waits for its timeout):
`panic_recovery_test.go` in `cassette`, `directstream`, `mediacore`, `videocore`, `playlist` and
`debridstream`.

## Tests that failed only on a loaded machine (#303, #304)

Three tests failed now and then under `-race` on a busy machine. Each one hid a real problem in
the server, fixed with a test that fails on the old code every time, and each test now waits for
the very thing it checks, with a long deadline (a bound for a broken run, not a guess of how long
it takes):

- **Plugin timers run in the order of their deadlines, and a cancelled one never runs** (#303):
  `ctx.setTimeout` and `ctx.jobs.debounce` each had a goroutine that queued the callback when it
  woke up, so a 5 ms timer whose goroutine woke up late ran after a 35 ms one, and a debounced
  call replaced (or a timeout cancelled) after its delay had passed, while the plugin was still
  busy, ran anyway. The context's timer queue (`plugin/ui/timers.go`) now runs every due timer,
  earliest first, on the plugin's scheduler, and takes a timer out of the queue only right before
  it runs, so a cancel from the plugin always wins. The queue is a heap (deadline, then the order
  the timers were set), so draining many timers stays fast (`BenchmarkTimerQueueDrain`: 10,000
  due timers in about 3 ms; the first version scanned them all for each one, over a second).
  Tests: `plugin/ui/timers_test.go` (a manual
  clock whose wake-ups the test fires in any order) and, in `extensionrepo/goja_plugin_test.go`,
  `TestGojaPluginTimersRunInDeadlineOrder`, `TestGojaPluginDebounceDropsCallReplacedAfterItsDelayPassed`
  and `TestGojaPluginSetTimeoutCancelledAfterItsDelayPassedNeverRuns` (they keep the plugin busy
  past the delays). `TestGojaPluginContextDXHelpers` waits for the debounced value instead of
  expecting it before a later timer.
- **No settings cache shared by every database** (#304): the torrent streaming settings were
  cached in a package variable that every `Database` in the process shared, so tests reset it
  between runs. When `TestAppSettingsPromptsNameEverySettingsSecretChange` gave up on a settings
  call after one second, the cleanup reset the variable while that call's save was still reading
  it (a data race in the test run), and the next test could see the settings an earlier one
  saved. Each database now caches its own (`TestTorrentstreamSettingsCacheBelongsToItsDatabase` in
  `database/db/player_settings_race_test.go`), so nothing shared is reset, and the settings tests
  wait for each call to end (`requirePromiseFulfilled`, `settingsCallDeadline`), failing at once
  with the reason if it is rejected.
- **An episode that ends while the playlist is still loading it moves on to the next one** (#304):
  the playlist dropped a request to play the next episode while another load was still running
  (an "is loading" flag), so an episode that ended before the load of that same episode had
  finished left the playlist stuck on it. It now waits for that load and only skips when the
  playlist already moved past the episode that ended, so one ending never advances twice
  (`TestPlaylistManagerEpisodeEndedWhileItsLoadIsFinishingStillAdvances` holds the load's "play
  episode" event in `playlist/manager_test.go`). An end reported before any episode is current
  (the start still running) moves nothing, so the first episode is never skipped
  (`TestPlaylistManagerEpisodeEndedBeforeAnyEpisodeIsCurrentDoesNotSkipTheFirst` holds the start's
  first event). The current episode changes before the "play
  episode" event is sent, in the order a client receives them (the current playlist, then the
  event); `TestPlaylistManagerNativeLifecycleAdvancesToNextEpisode` waits for the event itself
  (`waitForPlayEpisode`), not for the current episode.

## Plugin intervals and late playlist events (#314, #310)

- **Plugin intervals run on the timer queue** (#314): `ctx.setInterval` still had a goroutine
  per interval that queued a run every period. A plugin with 50 intervals ran 49 more goroutines
  than one with a single interval, the runs queued while an interval's callback was busy still ran
  after it cancelled itself, and intervals had no order with the timeouts. An interval is now a
  timer of the context's queue (`plugin/ui/timers.go`, `addInterval`): after each run the drain
  puts it back for its next deadline (one period after the last one, or after now when the plugin
  was busy past it: missed periods are skipped, not run in a burst), unless it was cancelled,
  also from its own callback; an interval that fails or panics keeps running, as in JavaScript,
  and the context's `Stop` clears it with the other timers. Tests: `plugin/ui/timers_test.go`
  (`TestTimerQueueInterval*`, `TestTimerQueueClearStopsIntervals`) and, failing on the old code,
  `TestGojaPluginSetIntervalCancelledInItsCallbackNeverRunsAgain` (28 runs instead of 1),
  `TestGojaPluginSetIntervalRunsInDeadlineOrderWithTimeouts` (`extensionrepo/goja_plugin_test.go`)
  and `TestPluginIntervalsUseNoGoroutineEach` (`extensionrepo/goja_plugin_leak_test.go`).

- **A late "episode ended" acts only on the episode it belongs to** (#314): the playlist applied
  a player session's "completed", "ended" and "terminated" to whatever episode was current when
  they arrived. When the user pressed "next" and episode 1's session reported its end only then,
  episode 2 was marked as watched and the playlist jumped to episode 3. Each time an episode is
  made current it gets a new number (`episodeGen` in `playlist/manager.go`); the session of the
  last "loaded metadata" is tied to the number current then, and an event of another session, or
  of a session whose episode is no longer current, is ignored. Marking the episode and moving on
  check that number again (`markCompletedIfCurrent`, `playNextEpisodeAfter(endedGen)`), so a
  "next" that lands in between still wins. Tests in `playlist/manager_test.go`:
  `TestPlaylistManagerLateEndOfThePreviousEpisodeDoesNotSkipTheNext` (fails on the old code: it
  waits until the media core passed the late end on, `waitForDispatch`, before episode 2's session
  starts) and `TestPlaylistManagerEndOfTheCurrentSessionAdvancesAfterAnEarlierSession` (the end of
  a reopened episode's new session still moves on).

- **Starting a new playlist is never undone by the one it replaces** (#310): the goroutines of
  the replaced playlist keep running for a moment. #339 had already stopped its cleanup from
  clearing the new playlist (regression test
  `TestPlaylistManagerCleanupOfTheReplacedPlaylistLeavesTheNewOneAlone`, which fails without that
  check); three other paths remained, each reproduced by holding the old goroutine at a step
  (`Manager.pauseAt`, nil in production) until the new playlist plays, in
  `playlist/replace_playlist_test.go`. A "terminated" of the old player that had decided to stop
  "the current playlist" stopped the new one
  (`TestPlaylistManagerStopOfTheReplacedPlaylistLeavesTheNewOneAlone`); the old playlist's start,
  still waiting to play its first episode, played the episode after the new playlist's first one,
  which was then skipped (`TestPlaylistManagerStartOfTheReplacedPlaylistDoesNotPlayIntoTheNewOne`);
  and a player event the old goroutine was still handling (or had queued) wrote its state over the
  new playlist's (`TestPlaylistManagerReplacedPlaylistIgnoresItsPlayerEventsInFlight`). Now the
  stop and the first episode check, under the manager lock, that their playlist is still the
  current one (`stopPlaylistIfCurrent`, `playFirstEpisode`), the old goroutine drops its queued
  events once its context ended, and its state writes check the same under the lock a new
  playlist resets the state under (`setStateIfCurrent`).

## Race detector in CI

Every pull request runs the whole Go suite with the race detector in the **Go (race detector)**
job (`go test -race -count=1 ./...`, same skip list as the normal test step). It is a required
check: a new data race fails the PR. Run it locally before you push:

```sh
CHECK_RACE=1 scripts/check.sh ./internal/<the packages you touched>/...
```

- `TestDatabaseCleanupManager` is left out of the PR job only: it is a disk stress test (it writes
  several GB to SQLite) that takes over 15 minutes with `-race`. It still runs in the normal
  `go test` step of every PR.
- The weekly **Race detector (weekly)** workflow (`.github/workflows/race-weekly.yml`, Mondays, or
  by hand from the Actions tab) runs the whole suite with `-race -count=3`, then that test once
  with `-race`.
  Repeating the run catches races that only show up now and then. A failure there is a real bug:
  open an issue, don't re-run until it is green.
- Don't hide a race behind a skip. If a test races, fix the code or the test (see "Data races"
  above if present, and "Keeping tests deterministic" below).
- Tests must also pass when run more than once in the same process (`-count=3`): reset package
  globals they depend on, like the failed-login rate limiter that was a package variable of `internal/handlers` (a field of the security module's handler since S-19 (b))
  (`useFreshAuthFailureLimits`).
