# Architecture overview and the refactor plan
<!-- summary: Where the server is going: modules with layers and contracts, the dependency rule, the order of the refactor steps, how unused features are parked and which ones are -->

The server is a hard fork of Seanime v3.10.5. Today most of it hangs off one object,
`core.App` in `internal/core/app.go`, which knows most folders of `internal/`. The HTTP handlers
(in `internal/handlers/` until S-19 (b) moved them into modules) reached everything through it, and many folders depend on each other in a
circle. Two pull requests on different topics often touch the same files, and an unused feature
can't be removed without touching the others.

The refactor (umbrella issue #51; the TV app has its own, #60 in its repository) moves the server,
in small steps, to **modules**: one folder per feature of the product, each with its own layers,
talking to the others only through small contracts. Nothing changes for people using the app
along the way. The rules for contributors are in
[CONTRIBUTING.md](../../CONTRIBUTING.md#where-code-goes); the checks CI runs on the layout are in
[archtest.md](archtest.md).

## Target layout

```
main.go                      only calls host.Run
internal/
├── host/                    composition root: config → logging → databases → modules → HTTP
├── shared/                  technical code with no business rules
│   ├── config/  logging/  httpx/  events/  eventbus/  sqlitex/  settings/  hooks/  util/
├── modules/                 one folder per feature of the product
│   └── <module>/
│       ├── module.go        wiring: New(deps), Routes, Start/Stop, Service()
│       ├── contracts/       what other modules and the API may use
│       ├── domain/          rules and entities, no I/O
│       ├── application/     use cases; ports.go declares what they need
│       ├── infrastructure/  adapters, one subfolder per technology (sqlite/, llm/, …)
│       └── webapi/          thin Echo handlers
├── parked/                  unused features, as switched-off skeletons (see below)
└── archtest/                the architecture test
```

Planned modules: `subtranslate` (the pilot, born in this layout), `profiles`, `playback`,
`releases`, `debrid`, `catalog`, `library`, `episodetags`, `titleindex`, `tvupdates`,
`extensions`, `settings`, `auth`, `status` and `webui`. The exact borders of `catalog`, `library`
and `playback` are set when they move.

**Transitional folders.** `internal/releases/localfile` (`LocalFile` and its helpers) was split
out of `internal/library/anime` in S-17a. Phase 4 of S-17b split the rest of that model by whether
it needs `LocalFile` (all three keep `package anime` and the `Anime_` TypeScript names):

- `internal/modules/catalog/contracts/anime`: the auto-select and auto-downloader profile types
  (`AutoSelectProfile`, `AutoDownloaderRule`, …). Only the standard library, so they are a contract.
- `internal/catalog/anime`: `NormalizedMedia` and the schedule items, with their caches. No
  `LocalFile`, but they still use legacy packages (`anilistapi`, `customsource`, `hook`, `util`).
- `internal/library/entries`: everything that holds or needs a `LocalFile`, which is the
  `Episode` itself (`Episode.LocalFile`, `FileMetadata`, `Type`), so also the entries, download
  info, episode collections, the library collection, missing and upcoming episodes and the
  playlists. It belongs to `library` (owner's decision); it stays here until `LocalFile` becomes a `releases` type (planned in S-14, not done there: see `internal/modules/releases/README.md` and `internal/modules/library/README.md`).

No catalog package imports `LocalFile` any more. The torrent and debrid code reaches the profile
types through the contract; only the torrent availability monitor and the torrent search still
import `internal/library/entries`, because they work on `Episode`, which carries a `LocalFile` in
its fields and in its TypeScript type. These folders sit outside `internal/modules` on purpose:
they import legacy packages (`hook`, `util`…), which `archtest` forbids in a module's contracts;
turning `LocalFile` into a `releases` type is left for after S-14.

The AniList types already moved (S-17b, phase 2): the generated GraphQL types, the
`AnilistClient` interface and their helpers are `internal/modules/catalog/contracts/anilist`, and
the metadata types `internal/modules/catalog/contracts/metadata`. Since phase 3 the catalog
module has its `module.go` and its first contract, `Catalog` (an anime's MyAnimeList id and
status, from the active AniList platform), and the `Platform` interface with its hook events is
`internal/modules/catalog/contracts/platform`. The code that legacy packages still build or call
waits outside the module, next to each other in `internal/catalog/`: the AniList client
(`anilistapi`; nine legacy packages call it), the AniList cache layer (`anilistcache`), the
AniList platform with its shared helpers (`anilist_platform`; `core.NewApp` builds it, also
from `mobile/`, which can't import a module) and the custom sources (`customsource`; seven
legacy packages use its ids and its manager). Phase 5 added the episode metadata provider
(`metadata_provider`, was `internal/api/metadata_provider`; 17 legacy packages hold one) and the
filler manager (`fillermanager`, was `internal/library/fillermanager`; `core` builds it). Legacy
code may import a module only through its `contracts`, so they move into the module's
`infrastructure/` once `core` stops building them. The catalog's tables (`accounts`, `mals`,
`media_fillers`, `media_metadata_parents`, `custom_source_*` in seanime.db, `media_snapshots` in
profiles.db) didn't move: their models and repositories are shared legacy code
(`internal/database`, `internal/profiles/metadata`) until S-19; since S-20 their migrations are the
catalog's own versioned lists ([database migrations](database-migrations.md)).
The fixture client for tests is `internal/testutil/anilistfixture`.

**The library (S-17c).** The watch history and "continue watching" (continuity) and the write of
an episode's progress to a profile's list are the `library` module: `contracts/continuity` (the
`Manager` interface the players, handlers and plugins hold), `contracts/progress.go`
(`Progress`; its only user, the desktop playback manager, is parked since S-16c), the manager in `application/continuity` and the
per-profile history store (`watch_history`, `episode_progress`) in `infrastructure/sqlite`.
`core.NewApp` still builds them, with constructors that host passes. See
`internal/modules/catalog/README.md` ("What is still outside the module and why").

**The per-profile lists (S-17d, #227).** Each profile's list entries, custom lists, favourites,
activity log and the list imports (`list_entries`, `custom_lists`, `custom_list_items`,
`favourites`, `activity_log` in profiles.db) and the playlist queries (seanime.db) moved into the
`library` module too: the contract `contracts/lists` (`Lists`, the platform behind the app's
AniList platform, and `ProfileList`, one profile's list, with the types the list endpoints answer
with; TypeScript names without prefix, as before), and `infrastructure/{localplatform,router,
importer,playlists}`. `core.NewApp` builds them with `library.NewProfileLists` and
`library.NewPlaylists`, which host passes; the handlers and `core` use only the contract. The
profile export keeps its file format, the profile's settings, theme and auto-select in the
profiles module (`application/importer`, S-12) and asks the library for its part
(`ExportLibrary`). The playlist store's interface is `PlaylistStore` in `internal/library/entries`,
next to `Playlist`, because a contract can't carry a type that holds local files yet (S-14). See
`internal/modules/library/README.md`.

**The profiles (S-12).** The local profiles are the `profiles` module
(`internal/modules/profiles`, see its [README](../../internal/modules/profiles/README.md)):
`contracts/` (imported as `profiles`: the `Profile` and its answers, the error codes the clients
match on, the request's profile in a `context.Context`, the playback attribution rule and the
`Service`, `PlaybackLane` and `ConnectionTags` interfaces; `contracts/sessions` and
`contracts/settings` for the viewer sessions and the per-profile settings), `application/` (the
relayed playback lane, the viewer sessions registry, the profile export format, the avatar
catalog), `infrastructure/` (the profile service, the settings store, the websocket tags) and
`webapi/` (the request middleware and the profile endpoints). `internal/host` opens profiles.db
through `internal/shared/sqlitex` (it only opens SQLite files: `_pragma=` options, WAL, the pool),
runs the versioned migrations of the modules with tables in it (one list per module since S-20,
[database migrations](database-migrations.md))
and passes the handle to the module and to the library (constructor injection, as with the
catalog's cache). `core.NewApp` gets the module's parts through `ConfigOptions.OpenProfiles` and
keeps the player glue (lane, viewer sessions, debrid, plugins) until `playback` (S-15). host
passes the module's middleware to the legacy route setup (`handlers.ModuleRoutes`). The list
endpoints (custom lists, favourites, entries, recently watched, activity) are the library's
`webapi/`; `internal/handlers/profiles_data.go` was split between both modules under the same
file name, so the web's endpoint group doesn't change. Two things stay where they are until their
owners move: the metadata snapshots (`media_snapshots`, `internal/profiles/metadata`, the
catalog's) and the per-profile auto-select (`profile_autoselect`, in the settings store, the
releases'; [table_owners.txt](../../internal/archtest/table_owners.txt) names `profiles` its
owner meanwhile).

**The title index and the TV updates (S-09, #227)** are small flat modules:
`internal/modules/titleindex` (`GET /api/v1/search/suggest`) and `internal/modules/tvupdates`
(`/api/v1/tv-updates/*`), each with `module.go`, `contracts/` and `webapi/` (the handlers kept
their file names, so the web's endpoint groups don't change). `internal/host` builds them
(`modules.go`) and reads their environment variables (`module_config.go`); the TV updates get
the viewer sessions and the playback lane through a `Playback` port that host passes
(`core.App.TVUpdatesPlayback`).

**The releases module (S-14).** Choosing a release for an episode moved to
`internal/modules/releases` without changing: the auto-select (`application/autoselect`, with
the "same work?" check, the subtitle-aware step, the name hints and the source guess of #71), the
track probe (`application/trackprobe`), the torrent analysis (`application/analyzer`), the
episode availability monitor (`application/availability`) and the local scanner's "this file is
episode N" logic (`application/matching`: matcher, file hydrator, media container and tree
analysis). The contract `contracts/` (package `releases`) has the `Releases`, `AutoSelect` and
`TorrentAnalyzer` interfaces and the types legacy code shares with them (TypeScript names without
prefix, as before). `core.NewApp` builds the services with `ConfigOptions.NewReleases` and
`NewEpisodeAvailability`, which host passes; core, the debrid client, torrent streaming and
plugins use only the contract, and `seanime trackprobe-stats` goes through `host.RunCommand`.
Reading the providers' `AnimeTorrent` stays in the extensions' contracts, the title
normalization that extensions use as `$scannerUtils` is `internal/util/titlenorm`, and
`LocalFile` stays in `internal/releases/localfile`. See `internal/modules/releases/README.md`.

The debrid services moved in S-13 (`internal/modules/debrid`): the `Provider` contract and its
types are `contracts/` (package `debrid`, TypeScript names `Debrid_…` as before), the TorBox,
Real-Debrid, AllDebrid, Premiumize and dummy adapters are `infrastructure/<service>/`, and the
module's own table `debrid_transfer_hashes` is `infrastructure/sqlite/`. Unlike the catalog's
packages, the adapters could go into `infrastructure/`: their only legacy builder was the debrid
client's provider switch, which became the module's `ProviderFactory` contract; `internal/host`
passes a constructor for it to `core.NewApp` (`ConfigOptions.DebridProviders`), and the module's
models (`ConfigOptions.ModuleModels`). `mobile/` passes neither (no debrid provider there). The
other debrid tables (`debrid_settings`, `dummy_debrid_settings`, `debrid_torrent_items`) stay in
`internal/database` while legacy code reads them, and the stream start moved to `playback` in
S-15. See `internal/modules/debrid/README.md`. S-15 (a) split the stream start into use cases
without moving it: `start_stream.go` (choose the release and file, add it, wait for the link,
hand it over), `cancel_stream.go`, `slots.go` (one slot for the relayed stream and one per client
for direct streams) and `language_wait.go` (the fallback when the release in the profile's
subtitle language isn't ready in time); `stream.go` keeps the types.

**The playback module (S-15 (b) and (c)).** The stream start and the players moved to
`internal/modules/playback` without changing (see its
[README](../../internal/modules/playback/README.md)): the debrid client is
`application/debridstream` behind the `Streams`/`DebridClient` contract (`contracts/`, TypeScript
names `DebridClient_…` as before); the direct stream manager, the video core, the media core, the
native player and the Matroska parser are `infrastructure/{directstream,videocore,mediacore,
nativeplayer,matroska}`; the Matroska types are `contracts/matroska` (`MKVParser_…`); the
per-device manual tracking is `application/manualtracking` with its routes in
`webapi/playback_manager.go`. `core.NewApp` gets the module's parts through
`ConfigOptions.NewPlayback`, and host adds the module (its routes) once `core.App` exists. Legacy
code uses the players through the **player port** `internal/player/ports.go`, next to the player
types: they hold local files and library entries, which no module contract can carry yet, so the
port moves into the module's contracts with them. The desktop mpv core target is gone (the mpv
core is parked). S-15 (d) moved the rest in: the viewer sessions' side of the debrid start
(`application/viewersessions`, routes in `webapi/debrid.go`), the playlist manager
(`application/playlist`), the transcoder (`infrastructure/transcoder`, was `internal/mediastream`,
behind the `Transcoder` player port, its settings cache in a `settings.Store`) and the direct
stream routes (`webapi/directstream.go`). Still to do: the start as a state machine (S-15 (e)).

The **extensions** module (S-18b, in several PRs; see its
[README](../../internal/modules/extensions/README.md)) started with the extension repository and
its routes: `application/extensionrepo` (was `internal/extension_repo`, TypeScript names
`ExtensionRepo_…` as before) installs, loads and lists the extensions and plugins, the
`/api/v1/extensions` routes are `webapi/extensions.go`, and core uses the repository through the
`Repository` contract, building the module through `ConfigOptions.NewExtensions`. The plugin API
followed (S-18b (b)): `application/plugin` (was `internal/plugin`, with `plugin/ui` and
`plugin/prompt`), without package variables: the repository builds the plugin app context (it was
the global `plugin.GlobalAppContext`) and core gives it the app's modules through
`ExtensionsParts.SetPluginModules`, which `internal/host` passes on field by field; the plugins'
storage table `plugin_data` is the module's `infrastructure/sqlite`. Then (S-18b (c)) the
JavaScript runtime: `application/gojaruntime` and `application/gojabindings` (were
`internal/goja`), without package variables; and the extension bank became an interface in the
contracts, implemented by `application/bank`, whose change notices go through the server's event
bus (`core.NewApp` creates the bus because the bank is built there; host gives the modules the
same bus). Then (S-18b (d)) the hook manager stopped being a global: the module creates it and core
passes it to everything that triggers a plugin hook. Last (S-18b (e)), its types moved into the
module's contracts (`contracts/hook`, was `internal/hook`; other modules trigger hooks) without
any package-level fallback manager, and the runtime helpers into `application/gojautil` (was
`internal/util/goja`) with the per-runtime lock registry owned by the runtime manager instead of
a package variable.

- **Layers only when they are needed.** A small module may be flat: `module.go`, `service.go`,
  `contracts/` and `webapi/`. `domain/` appears when there are rules worth testing without network
  or disk; `application/` when there is more than one use case or ports to fake in tests;
  `infrastructure/` when there is more than one external technology.
- **`core.App` and `internal/handlers` empty out** field by field and file by file; a temporary
  bridge in `internal/host` serves old code while it still needs a moved module.
  `internal/handlers` is gone since S-19 (b): see [The routes that were the legacy
  handlers'](#the-routes-that-were-the-legacy-handlers). Global state
  is replaced by values passed in, the riskiest ones last: the settings cache first (S-07, see
  [How the settings are read](#how-the-settings-are-read)), the hook manager and the plugin
  context at the end (both passed in since S-18b).
- **The Go module name (`seanime`) doesn't change**, and neither do the generated TypeScript type
  names: the web and the TV app don't notice a move (see [codegen](../development/codegen.md)).

## The dependency rule

**A module uses another module only through its `contracts` package.** Inside a module the
arrows point inwards:

| Layer | May import |
|---|---|
| `domain` | the standard library only (no `net`, `os`, `database/*`, `syscall`) and its own `domain` |
| `contracts` | its own `domain`, other modules' `contracts`, third-party packages; never Echo, GORM or another module's internals |
| `application` | its `domain`, its `contracts`, other modules' `contracts`; never its `infrastructure` or `webapi`, Echo or GORM |
| `infrastructure` | `application` (to implement its ports), `domain`, `shared` |
| `webapi` | `contracts` or `application`, `shared/httpx`; never its `infrastructure` |
| `module.go` | everything in its module; **only `internal/host` imports it** |

- **Talking by contract**: a module that needs something declares a port in its
  `application/ports.go`, and `internal/host` passes an adapter that calls the other module's
  `contracts`.
- **Talking by events** ("tell without waiting"): one in-process bus, `shared/eventbus`, with
  written delivery rules (publishing never blocks, a full buffer never drops events silently,
  order per publisher and event type, nothing arrives after unsubscribing). The rules are in
  [its doc.go](../../internal/shared/eventbus/doc.go), each with a test.
- **Each table has one owner.** Only the owner's `infrastructure` reads or writes it; the others
  ask through its `contracts`. The map is
  [internal/archtest/table_owners.txt](../../internal/archtest/table_owners.txt). The database
  files don't change: ownership is per table, not per file. The one documented exception is the
  `ON DELETE CASCADE` foreign keys to `profiles` in `profiles.db`.
  The map was confirmed in step S-03: a table of a parked feature belongs to `parked/<feature>`,
  and `mediastream_settings` belongs to `playback`, because `mediastream` is not parked.
- **Logs never print provider URLs**: they may carry credentials.

`internal/archtest` checks these rules on every `go test ./...`. Code that broke them before the
test existed is in a list of exceptions that can only shrink ([archtest.md](archtest.md)).

## Startup and the module lifecycle

`main.go` only calls `host.Run` (`internal/host/run.go`, which was `internal/server` until S-06).
Startup keeps Seanime's order: the header, the flags, `core.NewApp` (configuration, logger,
databases, the legacy services), the log file, the Echo app, the route setup
(`internal/host/routes.go`: the server-wide middleware, the event websocket, then **the modules'
routes** under the `/api/v1` group and its middleware), **the modules' `Start`** (in list
order), the HTTP server and the cron jobs.

- A module is a `host.Module` (`Name`, `Routes`, `Start`, `Stop`; `internal/host/module.go`),
  built from `host.Deps` and listed in `internal/host/modules.go`, which hands each module only
  the fields it uses, in the module's own `Deps`. Since S-08 the list has
  [episode tags](#the-first-module-episode-tags); since S-17b the `catalog` module comes first,
  and `activeModules` passes its `Catalog` contract to the modules after it (`Deps.Catalog`).
- `internal/host/legacy.go` builds the modules' dependencies from `core.App` while it exists:
  the logger, the event bus, the data folder, "is the server offline", and `ActivePlatform`
  (the AniList platform in use, read from `core.App`'s `AnilistPlatformRef` on every call; the
  catalog module answers its `Catalog` from it).
- If a module can't start, the ones already started stop and the server exits, as it does when a
  database can't open.
- **Shutdown** is unchanged: on SIGINT or SIGTERM (`docker stop`), the logger's signal handler
  writes the log buffer to the log file and exits with code 0. When the self-updater takes over,
  the modules stop in reverse order, then the event bus closes, then `core.App`'s cleanups run,
  last added first (#325): the playback module and the other parts built after the app stop, the
  work started with `App.RunInBackground` is waited for, and the databases `NewApp` opened
  (`profiles.db`) close last.
  Calling the modules' `Stop` on SIGTERM too is left for the first module that has something to
  stop.
- `internal/host/run_test.go` is the startup smoke test: it starts the real server on an empty
  data folder, checks that `/api/v1/status` answers, sends SIGTERM and checks the exit code and
  the log file. It runs in `go test ./...` and in the race job.
- `internal/host/settings_characterization_test.go` locks what startup and saving the settings do
  today (what is cached, which modules are built again, what the API and the websocket show),
  before S-07 changes how the settings are kept ([Go tests](../development/testing.md#characterization-tests-of-startup-and-the-settings-110)).

## The routes that were the legacy handlers'

S-19 (b) (#344) moved the last route files of `internal/handlers` into modules, by owner:

| Module | Routes (files kept their names, so the web's endpoint groups don't change) |
|---|---|
| `security` (new) | the server password check and its failed-login limit, the features check, the client identity, CORS, the trusted local and strict mode boundaries, the privileged guards (`webapi/guards.go`), the AniList login and logout |
| `system` (new) | status, home items, logs, memory profiles, announcements, app updates and their downloads, the torrent file download (`download.go`), API docs, the video and image proxy, the event websocket and its side of the viewer sessions; the features that can be switched off (`contracts/features`, was `internal/core`) |
| `settings` (new) | settings, first setup, theme |
| `catalog` | AniList, MyAnimeList, metadata, manga lists, custom sources, the anime episode collection |
| `library` | library collection, anime entries, local files, folder picker, open in explorer, file caches, watch history (continuity) |
| `playback` | transcoder, video core, playlists, torrent streaming |
| `debrid` | debrid settings and the torrents on the account (`debrid.go`, still shared with the playback module's debrid stream routes in the web's DEBRID group) |
| `releases` | torrent search, auto-select profile |
| `profiles` | the per-profile hooks of the global routes (`webapi/profiles_hooks.go`, the `Hooks` type) |
| `extensions` | the events the clients send over the websocket (`webapi/events_webview.go`) |

How they are wired:

- **The legacy app through an adapter.** Each module's webapi declares, in an `App` interface,
  only what its routes read from `core.App`; `internal/host/legacyapp` implements all of them over
  a `*core.App` (core's methods are promoted, its fields read by getters on every call). The
  modules never import `internal/core`, and the adapter goes away with `core.App`.
- **Each other through ports.** The security module's `Guards`, the profiles module's `Hooks` and
  the system module's status are passed in by host (`internal/host/web_modules.go`) to the routes
  that need them; each webapi declares the methods it uses (`Security`, `ProfileHooks`, ...).
- **New modules and web routes.** `security`, `system` and `settings` are `host.Module`s. The routes
  added to existing modules are their `Web` (`NewWeb` in the module root), which host mounts on the
  normal server and on the mobile server alike (the mobile server builds those routes without the
  catalog, library, debrid or releases modules, as it served them before).
- **No package-level state.** The handlers' caches, the rate limit counters, the video proxy's
  clients and the download challenges are fields of each handler (one value per server).
- **The route setup** is `internal/host/routes.go` (was `InitRoutesWithModules`), with the same
  middleware order: trusted local boundary, CORS, logging, recovery, client identity, HEAD; on
  `/api/v1` the password check, the profiles, the features check. The route tests of
  `internal/handlers` are in `internal/host` with their golden files; every route's answer in every
  access mode is locked by `route_responses_characterization_test.go` (and
  `mobile/route_responses_characterization_test.go`).

## The first module: episode tags

`internal/modules/episodetags` (S-08) is the first module and the example the next ones copy.
Its endpoint, `GET /api/v1/anime/episode-tags/{id}`, answers exactly as before.

```
internal/modules/episodetags/
├── README.md         one line per folder: why it exists
├── module.go         New(Deps): builds the adapters, the use cases and the handler from Deps
│                     (Config included); Name, Routes, Start, Stop, Service
├── contracts/        Service (ForMedia) and the answer: Response, Status
├── domain/           Kind and KindOf (canon, filler, recap, mixed), Entry (one anime's data),
│                     Airing (which AniList statuses count as airing)
├── application/      ports.go (Fetcher, Cache, Catalog); Manager (cache first, background
│                     fetches, refresh intervals); Service (AniList id → MAL id → tags)
├── infrastructure/
│   ├── jikan/        the Jikan-compatible APIs: pacing, failover, cooldowns (Fetcher)
│   └── filecache/    one JSON file per anime in <data dir>/episode-tags (Cache); the file
│                     format is its own type, mapped to and from domain.Entry
└── webapi/           the handler, thin: read the id, ask the Service, answer with httpx
```

- **What it gets from `internal/host`** (`episodetags.Deps`): the logger (it adds
  `"module":"episodetags"` with `logging.ForModule`), the data folder, "is the server offline",
  `Catalog`, and its `Config` (`Disabled`, `Providers`). **The module never reads the
  environment:** `internal/host/module_config.go` reads `SEANIME_EPISODE_TAGS_DISABLED` and
  `SEANIME_EPISODE_TAGS_PROVIDERS` into that typed `Config` (tested there). It reads no app
  settings.
- **Persisted formats live in `infrastructure/`** with their own type (decided for the cache
  files; question 19 (d) of the plan): `domain.Entry` has no `json:` tags, and
  `filecache.fileEntry` is the file format. Tests load files written by earlier versions and
  check that saving writes the same bytes.
- **Every folder has a reason**, written in the module's `README.md`; there are no files just
  to fill the template (one-function files go in the file they belong to).
- **Talking by contract:** the module needs an anime's MyAnimeList id, which is the catalog's
  data. It declares the port `application.Catalog`; the catalog module's `contracts.Catalog` has
  the same method, and `internal/host` passes it (until S-17b, `legacy.go` answered it from the
  AniList platform; nothing in episode tags changed when the catalog module took over).
- **Tests per layer:** `domain` (rules), `application` (with fakes of the ports),
  `infrastructure/jikan` (a fake provider over HTTP), `infrastructure/filecache` (a temporary
  folder), `webapi` (the exact bytes of each answer) and `module_test.go` (the whole module
  through its route, with a fake provider and a real folder).
- **Codegen:** in a module's `webapi/`, only functions with an `@route` comment are endpoints
  and test files are skipped, so helpers and tests can have doc comments
  ([codegen](../development/codegen.md#how-handlers-are-read)).

## How the settings are read

The app settings (the `settings` table of `seanime.db`: library, media player, torrent clients,
AniList, …) are cached in memory, because almost every request reads them. Since S-07 the cache
is a **store** (`internal/shared/settings.Store`, the value behind an `atomic.Pointer`) instead
of the package variable `db.CurrSettings`, which was read and written without a lock (a data
race between a save and the readers).

- `internal/host` creates the stores at startup (`newSettingsStores` in `legacy.go`) and passes
  them to `core.NewApp` (`ConfigOptions.Settings`), which gives them to the app database
  (`db.NewDatabaseWithSettingsStore`) and to the offline-mode database (`local.NewManager`).
  A database opened without one (tests, tools) gets its own, so tests never share a cache.
- **Reading is unchanged:** `Database.GetSettings` answers from the store; if it is empty it
  reads row 1 once (an empty database gives empty settings, ID 0) and stores it. It returns a copy
  of the stored value, the caller's to change (#331).
  `Database.UpsertSettings` saves the row, then stores a copy of the caller's value: every later
  reader gets it, `core.App.Settings` and the modules get it when `InitOrRefreshModules` runs (every settings
  handler calls it right after saving). (The offline mode's store went with offline mode, parked in
  S-16a, #155.)
- **The bridge:** `db.CurrSettings()` (a function now, deprecated) reads the store `internal/host`
  created, for code that has no `*Database`. Nothing in the server
  uses them today; they go away in S-19.
- **The debrid settings** (S-13): `CurrentDebridSettings` and `CurrentDummyDebridSettings` became
  two more stores of the app database (`Database.DebridSettingsStore`,
  `DummyDebridSettingsStore`), created by `internal/host` with the app settings one
  (`core.SettingsStores.Debrid`, `DummyDebrid`). Their caching rules didn't change. This fixed
  the data race #201, together with the first setup, which changed the cached debrid settings in
  place before saving them (it saves a changed copy now).
- **Still to do** (not part of S-07): the transcoding settings cache moved to a store in S-15 (d)
  (`core.SettingsStores.Mediastream`); the torrent streaming one (`CurrTorrentstreamSettings`)
  became a store each `Database` creates for itself (#304); legacy code still changes the
  settings value it got in place before saving (#205)
  (the store can't prevent that race: the rule is to build a new value and save it); and each
  module will read only its own section through a small interface when it moves (PLAN §4.7 bis).
  The races that saving the settings causes in legacy modules are #109.

## The order of the steps

Every step is a sub-issue of #51 and a small pull request that keeps `main` green and changes
nothing users notice ([refactor PRs change no behaviour](../../CONTRIBUTING.md#refactor-pull-requests-change-no-behaviour)).

| Stage | Steps | Status |
|---|---|---|
| Documentation and rules | S-01a one file per change in `modifications/`; S-01b `docs/` by topic with an index and a link check; S-02 the rules in CONTRIBUTING and AGENTS, this page, no line limit in `archtest`; S-03 confirm the table owners, a test coverage baseline | done (#91, #97, #104, #106) |
| Safety nets | S-04 the generated types don't depend on where code lives (codegen check); S-05 the architecture test | done (#93, #95) |
| Skeleton | S-06 `internal/host`, `shared/{httpx,logging,eventbus}` and a startup smoke test; S-07 settings without a global variable | S-06 done (#107, [startup](#startup-and-the-module-lifecycle)); S-07 is #110 (tests first) and #111 ([settings](#how-the-settings-are-read)) |
| First moves | S-08 `episodetags` (the rehearsal); S-09 `titleindex` and `tvupdates`; S-10 the `subtranslate` work moved to its module | S-08 is #115 ([the first module](#the-first-module-episode-tags)); S-09 is #227 (with S-17d, [the library](#target-layout)) |
| What is used most | S-12 `profiles`; S-13 `debrid`; S-14 `releases` (auto-select, track probe, file analysis; the "this file is episode N" logic leaves the local scanner); S-15 `playback`, with starting an episode as a cancellable flow with visible states | S-12 is #230 ([the profiles](#target-layout)); S-14 is PR 2 of the grouped refactor, with S-16b ([the releases module](#target-layout)); S-15 (a), splitting the debrid stream start into use cases, is #235 (PR 3, with S-16c (b)); S-15 (b) and (c), the stream start and the players into the [playback module](#target-layout), are #240 |
| Parking | S-16 one pull request per parked feature (below) | |
| The rest | S-17 `catalog` and `library` (S-17a first splits the anime model from `LocalFile`); S-18a the extension contracts (the types extensions and plugins implement, the extension bank and the base of hook events) in `internal/modules/extensions/contracts`, without moving the runtime; S-18b `extensions` (plugins and hooks, last because of their races and their public contract) | S-18a is #171 (see `internal/modules/extensions/README.md`); S-17a is #172 ([transitional folders](#target-layout)); S-18b, in several PRs: (a) the extensions module, its routes and the extension repository is #269; (b) the plugin API #295; (c) the JavaScript runtime and the extension bank #299; (d) the hook manager passed in instead of a global #306; (e) `internal/hook` and `internal/util/goja` moved into the module #324 |
| Cleanup | S-19 `handlers/`, `core.App`, the shared models package and the exceptions list emptied and deleted; S-20 versioned migrations per module instead of `AutoMigrate` | S-19, in several PRs: (a) the startup characterization tests, `internal/cron` and `mobile` without `core.App`, the legacy handlers and `db_bridge` no longer import GORM is #320 (exceptions 12 → 8); S-20 is #323 ([database migrations](database-migrations.md)); (b) every route of `internal/handlers` moved into a module and the folder deleted is #344 (exceptions 8 → 7); next, the database models and the `gorm` exceptions |

The new subtitle translation features (S-11) come after the refactor, as the first new work in
the new layout.

How much of each package the tests covered before the moves started is in the
[test coverage baseline](coverage-baseline.md): a reference picture, not a CI check. Before a step
moves a package with little or no coverage, add tests that lock what it does.

## Parking a feature

Seanime has features this project doesn't use. They are **parked**: they stay as a
**switched-off skeleton**, and the old implementation is deleted from the tree.

```
internal/parked/<feature>/
├── README.md     what it did, a TODO list to bring it back in the new layout, and links to the
│                 old code under the git tag before-parking (exact paths)
├── contracts/    the interface a future implementation must fulfil
├── module.go     the switched-off implementation: everything returns ErrParked
├── webapi/       the same routes as today, all answering 501 with code feature_parked
└── models/       its GORM models, still registered, so existing databases open the same
```

- The git tag `before-parking` is created in both repositories before the first parking pull
  request; each `README.md` links to it.
- **Routes stay**, so the generated types don't change and the web and the TV app keep
  compiling. Every route answers `501 Not Implemented` with
  `{"error": "<feature>: this feature is parked in Garceslab Anime", "code": "feature_parked"}`
  (`internal/shared/parking`: `Respond`, and `ErrParked` for the switched-off implementation).
  The handlers keep their names, file names, `@route` comments and request `body` structs, and
  `contracts/` keeps the types they returned, with the same TypeScript prefix (a row in codegen's
  `moduleTypePrefixes`, see [codegen](../development/codegen.md#how-types-are-named)).
- **The web shows a parked feature disabled, with a "Coming soon" tooltip** (decided by the
  owner): its controls stay visible but can't be used, so nobody sees a `501` error. The shared
  wrapper is `ComingSoon` in `seanime-web/src/app/(main)/_features/parked/coming-soon.tsx`;
  parking a feature includes wrapping its entry points (#147). Normal use of the web and the TV
  app must never reach a parked route.

  | Before | After |
  |---|---|
  | ![Discord settings tab before](../images/parked-settings-discord-before.png) | ![Discord settings tab disabled, "Coming soon"](../images/parked-settings-discord-after.png) |
  | ![Library explorer button before](../images/parked-library-explorer-before.png) | ![Library explorer button disabled, "Library Explorer: coming soon"](../images/parked-library-explorer-after.png) |
  | ![Library scan button before](../images/parked-scanner-home-before.webp) | ![Scan buttons disabled, "Scan Anime Library: coming soon"](../images/parked-scanner-home-after.webp) |
  | ![Scanning settings before](../images/parked-scanner-settings-before.webp) | ![Scanning settings disabled, "Library scanning: coming soon"](../images/parked-scanner-settings-after.webp) |
  | ![Nakama settings tab before](../images/parked-nakama-settings-before.webp) | ![Nakama settings tab disabled, "Coming soon"](../images/parked-nakama-settings-after.webp) |

- **The tables** of a parked feature stay in `seanime.db`: `internal/host` passes the models of
  `parked/<x>/models` to the database (`db.Options.ExtraModels`), which migrates them with its own.
- **`module.go`** builds a value with `Name`, `Routes` (mounts `webapi/`), `Start` and `Stop`
  (a `host.Module`) and a `Parked` method that returns `true`; `internal/host` lists it next to
  the real modules and logs `host: Module parked` for it (instead of `Module started`). The architecture test's
  `parked` rule checks the layout: only `internal/host` imports a skeleton (its root and its
  `models`), a skeleton never imports another one, and it has `module.go`, `README.md` and no
  folders but `contracts/`, `webapi/` and `models/` ([archtest](archtest.md)).
- **Models and settings fields stay**, so existing databases open the same and the data is there
  if the feature comes back.
- Plugin APIs of a parked feature still exist but answer with an error.
- Only `internal/host` uses a skeleton. A module that needed the feature declares its own port and
  gets the switched-off implementation (for example `playback` with Discord presence).
- Why delete instead of a build tag: the old code would have to keep compiling and passing tests
  in a second build, and would keep showing up in searches and reviews. The tag keeps it one
  `git checkout` away.

### What is parked and what isn't

Decided by the maintainer. Ordered from least to most entangled; each row is one pull request (or
a few are grouped).

| # | Feature | Folders today | Decision |
|---|---|---|---|
| 1 | Discord Rich Presence | `discordrpc` | **Parked** (#123): `internal/parked/discord`. Modules that need it will get an empty `Presence` port. |
| 2 | Error reports | `report` | **Parked** (#124): `internal/parked/report`. The log viewer's anonymizer stays, in `internal/util/anonymize`. |
| 3 | Updater (already switched off) | `updater` | Parked. |
| 4 | Library explorer | `library_explorer` | **Parked** (#125): `internal/parked/libraryexplorer`. Renaming local files in bulk ("super update", `internal/library_explorer/superupdate.go`) stays: it doesn't use the scanner, so row 10 kept it. |
| 5 | Extension playground | `extension_playground` | **Parked** (#152): `internal/parked/extensionplayground`. Its route stays in the web's `EXTENSIONS` group. |
| 6 | Online streaming | `onlinestream` | **Parked** (#159): `internal/parked/onlinestream`. The two routes the TV's Online tab calls by itself answer an empty result instead of 501. |
| 7 | Offline mode | `local`, `platforms/offline_platform`, `platforms/simulated_platform` | **Parked** (#155): `internal/parked/offline`, its database `local.db` in `internal/parked/offline/models`. `offline = true` is ignored; the profile importer still reads the "no account" collection. |
| 8 | Torrent clients and auto-downloader | `torrent_clients`, `library/autodownloader` | **Parked** (#159): `internal/parked/torrentclients` and `internal/parked/autodownloader`. |
| 9 | Own torrent streaming (P2P, switched off) | `torrentstream` | Parked. |
| 10 | Local library scanner | `library/scanner`, `autoscanner`, `localfiles` | **Parked** (S-16b, after S-14 moved its matching to `releases`): `internal/parked/scanner` (scan, scan summaries, manual match, test dump, the automatic rescan and file watcher; its tables `scan_summaries` and `shelved_local_files` in `internal/parked/scanner/models`). The scanned files (`local_files`) stay readable and editable: the library, the anime entries and the TV app use them. |
| 11 | Nakama (watch together) | `nakama` | **Parked** (#235, S-16c (b)): `internal/parked/nakama` (connecting to another server, sharing the library as a host, watch parties; 25 routes). The library, the anime entries and the playlist editor only show this server's own files; the Nakama settings still load and save. The TV app never used it (its Nakama hooks are unused). |
| 12 | Desktop media players | `mediaplayers`, `mpvcore` | **Parked** (#225): `internal/parked/mediaplayers`, with the desktop playback manager (`library/playbackmanager`) and its global manual tracking (owner's decision). Direct streams always open in the video core. The manual tracking routes stay for the TV's direct play (per-device tracking in viewer sessions). The desktop app's mpv core ("MpvPrism") is **parked** too (#235, S-16c (b)): `internal/parked/mpvcore`. |
| — | Manga | `manga` | **Reader parked** (#159): `internal/parked/manga` (chapters, pages, sources, server downloads). The manga lists and entries (AniList data used by My Lists, Discover and the entry page) stay in `internal/manga`. It will be one of the first features brought back; the first TODO is choosing where the manga come from. |
| — | Electron and gomobile builds | `seanime-denshi/`, `mobile/` | Parked: the code is deleted and a `README.md` in a top-level `parked/` folder keeps what they did, the TODO list and the tag; they have no routes or models. |

**Not parked:** `mediastream` (the transcoder, which moves to `playback`), `directstream`,
`nativeplayer`, `videocore`, `mkvparser`/`matroska`, `continuity` and `customsource`. `playlist`
stays until it is clear whether the TV app uses it.

In the TV app, downloads, offline mode, online streaming, manga and Nakama are parked the same
way; the native code for Android, iOS, Android TV, tvOS and Tizen stays, without a CI build.
