# Releases module

The releases module chooses what to play for an episode: it searches the torrent providers, ranks
the releases with the profile's auto-select settings, checks that a release is the same work and
has the profile's subtitle or dub language (reading the MKV header of cached files: the track
probe), and finds the episode's file inside the chosen release. It also watches whether recent
episodes are out yet (the "available / waiting" marks of the library). Refactor step S-14 moved
it here, without changing what it does, from `internal/torrents/{autoselect,trackprobe,analyzer,
availability}` and the matching part of the local library scanner (`internal/library/scanner`,
parked right after: `internal/parked/scanner`).

## Folders

- `module.go`: the wiring (only `internal/host` imports it). `New(Deps)` takes the logger, the
  torrent search (`internal/torrents/torrent`), the metadata provider and an AniList platform,
  and is the contract's `Releases`: `NewAutoSelect` (one per user, with its own status callbacks;
  all of them share one AniList relations cache for the "same work?" check), `TorrentAnalyzer`,
  `NewTrackProbeCache`, `NewTrackPreference` and `ParseLanguages`. `NewEpisodeAvailability` builds
  the availability monitor. Those dependencies are still built by `core.NewApp`, so host passes
  constructors (`newReleases` and `newEpisodeAvailability` in `internal/host/legacy.go`) through
  `core.ConfigOptions.NewReleases` and `NewEpisodeAvailability`. core builds one set of services
  on the playback platform (the debrid client and torrent streaming, so plugins too) and one on
  the app's platform (the availability search). `RunTrackProbeStats` is `seanime
  trackprobe-stats` (`host.RunCommand`). No routes and no background work of its own.
- `contracts/` (package `releases`; import it as
  `releases "seanime/internal/modules/releases/contracts"`): what legacy code uses. The
  `Releases`, `AutoSelect` and `TorrentAnalyzer` interfaces, the auto-select's shared types
  (`Result`, `StreamAutoSelectStatusPayload`, `AutoSelectCandidate`, `StepTimings`,
  `TorrentWithCacheStatus`, `TorrentClient`, `SelectionMode`, `FindOption`/`WithTrackProbe`,
  `WithStatusClient`/`StatusClient`, the errors), the track preference and the track probe's
  options, result types (`Track`, `Tracks`, `Kind`) and cache interface. TypeScript names keep no
  prefix, as in `internal/torrents/autoselect`.
- `application/autoselect`: the search, the ranking, the "same work?" check (`identity.go`,
  `identity_franchise.go`), the subtitle-aware step (`track_select.go`), the name hints and the
  source guess (`language_hints.go`, `source_guess.go`, #71), the season guard and the episode
  file fallback. Its `contracts.go` gives the contract's types their old names inside it.
  `TrackProbeOptions` here embeds the contract's options and adds the package's own preference
  type (with the rules' methods) and the test and search hooks.
- `application/trackprobe`: reading the track list of a remote MKV with Range requests, its disk
  cache, the language and codec rules and the `trackprobe-stats` report. It is under
  `application/` and not `infrastructure/` because the auto-select uses its language rules
  (an application package can't import its own infrastructure); splitting the HTTP reader behind
  a port is a TODO below.
- `application/analyzer`: which file of a release is which episode (package `torrent_analyzer`),
  with the matching below.
- `application/matching`: "this file is that anime's episode N", moved from the local scanner:
  the matcher, the file hydrator (absolute numbering through the media tree, AniDB episodes,
  specials, NC), the media container and tree analysis, the matching config, the scan logger and
  the matching and hydration hook events (TypeScript prefix `Scanner_`, as before). The scan
  summary logger stayed with the scanner (parked): only the scanner and the manual match passed
  one. The title normalization it uses is `internal/util/titlenorm` (see below).
- `application/availability`: the episode availability monitor (package `availability`).
- `domain`: rules without I/O. `AbsoluteEpisodeAt` maps a file named by season and episode
  (`S04E07`) to the absolute episode of an absolutely-numbered entry from the episode metadata's
  positions (#150); the file hydrator uses it for a release's files. `device_rank.go` holds the auto-select's device-aware ranking (#100, plan §6): plays-here group, subtitle level, then the ones that need conversion; `autoselect/track_select.go` applies it with the fit the caller's `TrackProbeOptions.Fit` gives (the playback decision ladder).

## What changed inside, and why

Nothing that the app does. Two kinds of change were needed to follow the module rules:

- **No package-level variables** (archtest `globals`): the tables and patterns of the moved code
  (language tables, codec tables, release name patterns and word lists) are functions that build
  them; the matcher's reusable buffers belong to each `Matcher`; the "same work?" relations cache
  (24 h) belongs to the module and is shared by its auto-selects (it was one per process). The
  language table (`trackprobe.Languages`) and the auto-select's name rules (`autoselect.NameRules`)
  are built once by `releases.New` and shared by every auto-select and track probe: building them
  on each call made ranking a search slower than before the move. With them shared, ranking 18
  releases takes the same as before (about 14 ms; the name hints of the 18 names 0.22 ms, see
  `BenchmarkFilterAndSort` and `BenchmarkNameHints` in `application/autoselect`). The
  characterization tests (golden files next to each package) pass unchanged.
- **Legacy code uses only the contract**, so the types it shares with the auto-select moved to
  `contracts/` and the analysis result is an interface (`AnalyzedFile` with `GetIndex`, `GetPath`
  and `GetName`).

## What is still outside the module and why

| What | Where | Why |
|---|---|---|
| Reading the torrent providers' results (`AnimeTorrent`) and the provider search | `internal/modules/extensions/contracts/hibike/torrent`, `internal/torrents/torrent` | the extensions' anticorruption layer (plan §4.6 bis); the search repository is built by `core` and used by many legacy packages |
| `LocalFile` | `internal/releases/localfile` (`Anime_LocalFile`) | the analysis gives each file a `LocalFile`, but so do the library entries, playlists, players and the web's and TV's types: turning it into a releases type (`CandidateFile`) is a rewrite, left for a later step |
| The title normalization and string similarity | `internal/util/titlenorm` | extensions use it as `$scannerUtils` (`internal/modules/extensions/application/gojabindings`), and it keeps compiled patterns and pools as package-level variables, which a module can't have |
| The auto-select profile and its routes | `internal/modules/catalog/contracts/anime` (`AutoSelectProfile`), `internal/handlers/torrent_search.go`, `internal/database/db_bridge/autoselect_profile.go`, and the per-profile copy in `profiles.db` | the profile type is a catalog contract since S-17b; the per-profile auto-select waits for the owner's decision on S-12 |
| Starting a stream (the user of most of this) | `internal/modules/playback/application/debridstream` (the `playback` module since S-15 (b)), `internal/torrentstream` | `playback` |

## TODO

- Move the pure rules (identity, ranking, numbering, language and codec tables) to `domain/`
  once they don't need legacy packages, and put the track probe's HTTP reader and cache in
  `infrastructure/` behind a port.
- `LocalFile` → a releases `CandidateFile` (plan S-14), with the codegen row for `localfile`
  removed.
- The fix of #98 (keep going after provider errors within a time budget) was not part of this
  move; it is a separate `fix` pull request.

## Routes moved from the legacy handlers

- `webapi/` (S-19 (b), #344): the torrent search (with the debrid services' instant availability) and the auto-select profile, moved from `internal/handlers/torrent_search.go`. The module root exposes them as `Web` (`NewWeb`), mounted by `internal/host` on both servers; a profile's own auto-select profile comes from the profiles module's hooks.

## Tables in seanime.db

The releases module owns `auto_select_profiles` in seanime.db. Its code is
`infrastructure/sqlite` (`Store`, with the `AutoSelectProfile` model) since refactor step S-19
(c); `internal/database/db_bridge` keeps the per-profile hooks around it. `database.go` registers
the table (owner `releases`, version 1).
