# Release choosing moves into its own module; the local library scanner is parked (#229)

Date: 2026-12
Files: `internal/modules/releases/`, `internal/util/titlenorm/`, `internal/parked/scanner/`, `internal/torrents/`, `internal/library/scanner/`, `internal/library/autoscanner/`, `internal/library/summary/`, `internal/core/`, `internal/host/`, `internal/debrid/client/`, `internal/torrentstream/`, `internal/plugin/`, `internal/handlers/`, `internal/database/`, `main.go`, `codegen/internal/`, `seanime-web/src/`

## 2026-12 (refactor steps S-14 and S-16b, #229)

- **The releases module** (`internal/modules/releases/`): Seanime's auto-select
  (`internal/torrents/autoselect`), the track probe, the torrent file analyzer
  (`internal/torrents/analyzer`), the availability monitor and the matching part of the library
  scanner (matcher, file hydrator, media container and tree analysis) moved here without changing
  what they do. Legacy code uses them only through `contracts/`; `internal/host` builds them for
  `core.NewApp` (`ConfigOptions.NewReleases`, `NewEpisodeAvailability`). The moved code keeps no
  package-level variables: tables and patterns are functions, the matcher's buffers belong to the
  `Matcher`, and the relations cache of the "same work?" check belongs to the module. The
  scanner's title normalization, which extensions use as `$scannerUtils`, is
  `internal/util/titlenorm`. `seanime trackprobe-stats` goes through `host.RunCommand`.
  Characterization tests (golden files) of the rules, the analysis, the availability and the
  library routes pass the same before and after. See `internal/modules/releases/README.md`.
- **The local library scanner is parked** (`internal/parked/scanner/`): Seanime's library scan
  (`POST /api/v1/library/scan`), the automatic rescan and its file watcher, the scan summaries,
  the manual match of unmatched files and the test dump are switched off; their routes answer
  `501 feature_parked`, the plugin functions `ctx.scanner` and `ctx.autoScanner` throw, the scan
  hooks never fire, and the web shows the scan buttons, the manual match, the scan summaries and
  the scanning settings as "Coming soon". The tables `scan_summaries` and `shelved_local_files`
  stay (registered by host). The files already scanned stay readable and editable (library
  collection, anime entries, local file routes, the bulk rename). The database cleanup no longer
  trims `scan_summaries` (nothing writes it). See `internal/parked/scanner/README.md` and
  `docs/architecture/overview.md`.
