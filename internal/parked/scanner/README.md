# Local library scanner (parked)

**Parked** in refactor step S-16b (#51), right after S-14 moved its matching rules into the
releases module: switched off, with only this skeleton and its tables left. Garceslab Anime plays
from debrid services on demand and has no local library, so scanning folders on the server's disk
wasn't used.

## What it did

- **Scan** (`POST /api/v1/library/scan`, the web's "Scan library" and the library's first
  setup): walked the library folders (the main one and the extra ones), parsed every video file
  name, fetched the candidate anime from AniList (the user's collection, optionally "enhanced"
  with AniList searches or the anime-offline-database), matched each file to an anime (title
  normalization, token index, scoring of titles, seasons, parts, years and formats), hydrated it
  with its episode number (the media tree for absolute numbering, AniDB episodes, specials and
  NC files) and saved the result as the "local files" (`local_files`). Locked and ignored files
  could be kept as they were. Files of a library folder that was missing were "shelved"
  (`shelved_local_files`) and brought back on a later scan.
- **Scan summaries** (`GET /api/v1/library/scan-summaries`, the web's Scan summaries page): what
  each scan matched, why, and what stayed unmatched (`scan_summaries`; the database cleanup
  trimmed the old ones).
- **Automatic rescan** (auto scanner): a file watcher on the library folders told it when files
  were added or removed, and after a wait it scanned again (setting `autoScan`); "Refresh library
  on start" scanned at startup. It sent the `auto-scan-started` / `auto-scan-completed` and
  `library-watcher-file-*` events and a desktop notification.
- **Manual match** (`POST /api/v1/library/anime-entry/manual-match`, the web's "Resolve unmatched
  files"): matched chosen unmatched files to a given anime with the scanner's hydrator and locked
  them.
- **Test dump** (`POST /api/v1/test-dump`): a development route that listed the media the
  scanner's media fetcher found for a folder.
- Plugins: `ctx.scanner.scan(...)`, `ctx.autoScanner` (`notify`, `runNow`, `isEnabled`,
  `isWaiting`, `isScanning`, `getWaitTimeMs`) and the scan hooks (`onScanStarted`,
  `onScanFilePathsRetrieved`, `onScanLocalFilesParsed`, `onScanCompleted`,
  `onScanMediaFetcherStarted`, `onScanMediaFetcherCompleted`).

## What is left

- `webapi/`: the same four routes, in files with the old names (`scan.go`, `scan_summary.go`,
  `anime_entries.go`, `manual_dump.go`, so the web's endpoint groups don't change); each answers
  `501` with
  `{"error": "Local library scanner: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
- `contracts/`: the `Scanner` and `AutoScanner` interfaces a new implementation must offer, the
  scan hook events (`hook_events.go`; the hooks are still defined in the hook manager (`internal/modules/extensions/contracts/hook`), so plugins
  that register them keep loading; they never fire) and, in `contracts/summary`, the scan summary
  types the summaries route returned (`Summary_ScanSummaryItem`, ...).
- `models/`: the tables `scan_summaries` and `shelved_local_files` in seanime.db, registered by
  `internal/host` so the tables and their data stay, migrated as before (`Models_*` names kept).
- `module.go`: the switched-off implementation (`Scanner()` returns `ErrParked`, `AutoScanner()`
  does nothing) and the module `internal/host` lists, which mounts the routes.
- Plugins: `ctx.scanner.scan` and every `ctx.autoScanner` function throw
  "Local library scanner: this feature is parked in Garceslab Anime".

## What still works (not parked)

- **The files already scanned.** `local_files` stays in `internal/database/models`: the library
  collection (`GET /api/v1/library/collection`), the anime entries, the missing and upcoming
  episodes, the web's library and the TV app's "on the server" episodes still read them, and the
  local file routes (`/api/v1/library/local-files` list, edit, lock, ignore, delete, import,
  dump, `PATCH /library/local-file`, `DELETE /library/empty-directories`) still edit them. The
  bulk rename ("super update", `PATCH /library/local-files/super-update`, in
  `internal/library_explorer`) doesn't use the scanner and stays too.
- **The matching rules.** "Which anime and episode is this file" (the matcher, the file hydrator,
  the media container and tree analysis) moved to the releases module in S-14
  (`internal/modules/releases/application/matching`): choosing the episode's file inside a debrid
  or torrent release (the torrent analysis) uses them. Their hooks (`onScanMatchingStarted`,
  `onScanLocalFileMatched`, `onScanMatchingCompleted`, `onScanHydrationStarted`,
  `onScanLocalFileHydrationStarted`, `onScanLocalFileHydrated`) still fire there. The title
  normalization is `internal/util/titlenorm`, which extensions still use as `$scannerUtils`.
- The library settings (`autoScan`, `scannerMatchingAlgorithm`, `scannerMatchingThreshold`,
  `scannerUseLegacyMatching`, `scannerConfig`, `refreshLibraryOnStart`...) load and save as
  before; nothing reads the scanner ones. The library size shown in the web is still computed.
- The web shows the scan buttons, the scan summaries page and the manual match as
  "Coming soon". The TV app never called these routes; it only refreshes its library when the
  (now silent) scan events arrive.

## TODO to bring it back

Future work: [#144](https://github.com/YTvictorworld/garceslab-anime-server/issues/144) (all parked features: [#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. The local files belong to the `library` module (`internal/archtest/table_owners.txt` names it
   as the owner of `local_files`, since the library and the TV kept using them): move the table
   to its `infrastructure/` and let the scan write them through the library's contract.
2. Make the scan a module implementing `contracts.Scanner`: folder walking and the file watcher
   in its `infrastructure/` (tests on a temporary folder), the media fetching through the
   catalog module's contracts, the settings read through the settings store passed in.
3. Match and hydrate with the releases module's matching through a contract (add what it needs
   to `internal/modules/releases/contracts`), so the scanner and the torrent analysis agree.
4. Bring back the automatic rescan as a job the module starts and stops (the old one was a
   goroutine with a timer), the "refresh library on start" setting, the scan summaries
   (`models/` into the module's `infrastructure/`, with the summary logger) and shelving.
5. Fire the scan hooks again, give `ctx.scanner` and `ctx.autoScanner` back to plugins, make the
   routes answer, enable the web's buttons and pages, and remove the scanner from the parked list
   in `docs/architecture/overview.md`.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`), and the last version before this step in the history of `main`:

- `internal/library/scanner/`: `scan.go` (the scan, shelving), `media_fetcher.go` (the candidate
  anime: collection, enhanced search, offline database), `localfile.go` (listing a folder),
  `watcher.go` (the file watcher), `ignore.go`, and their tests (`scan_test.go`,
  `scan_shelving_test.go`, `media_fetcher_test.go`, `localfile_test.go`). The matching files of
  the same folder (`matcher.go`, `hydrator.go`, `media_container.go`, `media_tree_analysis.go`,
  `config.go`, `scan_logger.go`, `title_normalization.go`, `efficient_dice.go`, `pools.go`) moved
  in S-14 (see above).
- `internal/library/autoscanner/` (the automatic rescan) and `internal/library/summary/` (the scan
  summary logger and types; the types are in `contracts/summary` now).
- `internal/handlers/scan.go`, `scan_summary.go`, `manual_dump.go` (now in `webapi/`) and
  `HandleAnimeEntryManualMatch` in `internal/handlers/anime_entries.go`.
- `internal/database/db_bridge/scan_summary.go`, the shelved local file queries in
  `db_bridge/localfiles.go` and `db/localfiles.go`, the scan summary trim in
  `db/cleanup_manager.go`, and the `ShelvedLocalFiles` and `ScanSummary` models (now in
  `models/`).
- The scanner parts of `internal/core/app.go`, `modules.go`, `watcher.go`, `anilist.go` and
  `profiles.go`, and `internal/plugin/scanner.go`, `other.go` and `app_context.go`.
- The web: `seanime-web/src/app/(main)/_features/anime-library/_containers/scanner-modal.tsx`,
  `unmatched-file-manager.tsx`, `src/routes/_main/scan-summaries/`,
  `_features/library-watcher/library-watcher.tsx` (still there, disabled where they start a scan).
