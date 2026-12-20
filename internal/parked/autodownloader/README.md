# Auto-downloader (parked)

**Parked** in refactor step S-16a (#51, #155): switched off, with only this skeleton and its
tables left. Garceslab Anime plays from debrid services and torrent streaming on demand, so
downloading new episodes in advance wasn't used, and the torrent clients it sent them to are
parked too.

## What it did

- **Rules** (one or more per anime): which torrents to take for an anime in the user's list:
  title to compare ("contains" or "likely"), release groups, resolutions, terms to add or
  exclude, seeders and size limits, episode type ("recent": the new episodes, or "selected":
  given episode numbers), providers, destination folder, an optional profile. Stored as JSON
  (`anime.AutoDownloaderRule`) in `auto_downloader_rules`.
- **Profiles**: shared scoring (conditions that add points, block or require a term, minimum
  score, resolutions, a delay to wait for a better release...), as JSON
  (`anime.AutoDownloaderProfile`) in `auto_downloader_profiles`.
- **Runs**: every `interval` minutes (at least 15), or on demand, it fetched the latest torrents
  from the torrent provider extensions, matched them to the rules, picked the best candidate per
  episode (with an optional delay to wait for a better release), and sent it to the torrent client
  or the debrid service ("download automatically"), or put it in the queue
  (`auto_downloader_items`) for the user to download. A **simulation** ran the same check without
  downloading and returned what it would have done. After a library scan it removed queued items
  that were now downloaded.
- Plugins could change every step through ten hooks (`onAutoDownloaderRunStarted`,
  `...MatchVerified`, `...BestCandidateSelected`, `...BeforeDownloadTorrent`, ...), call
  `ctx.autoDownloader` and read or write the rules, profiles and queue through
  `$database.autoDownloaderRules`, `$database.autoDownloaderProfiles` and
  `$database.autoDownloaderItems`.
- Routes: the fifteen `/api/v1/auto-downloader/*` routes (run, simulation, rules, profiles,
  queued items). The torrent client route that downloads a queued item
  (`/torrent-client/rule-magnet`) is in the parked torrent clients.

## What is left

- `models/`: the three tables in seanime.db (`auto_downloader_rules`, `auto_downloader_profiles`,
  `auto_downloader_items`), registered by `internal/host` so the tables and their data stay,
  migrated as before. The types keep their generated names (`Models_AutoDownloaderItem`).
- `contracts/`: the `AutoDownloader` interface a new implementation must offer, the route and hook
  types (`SimulationResult`, `Candidate`, `NormalizedTorrent`, generated `AutoDownloader_*`) and
  the hook event types (`hook_events.go`). The hooks are still defined in the hook manager (`internal/modules/extensions/contracts/hook`), so
  plugins that register them keep loading; they never fire.
- The rule and profile types stay in `internal/modules/catalog/contracts/anime/autodownloader_types.go`
  (`Anime_AutoDownloaderRule`, `Anime_AutoDownloaderProfile`...; a catalog contract since S-17b
  P4): the routes, hooks and the web use them.
- `module.go`: the switched-off implementation (`AutoDownloader()` returns `ErrParked`) and the
  module `internal/host` lists, which mounts the routes.
- `webapi/auto_downloader.go`: the same fifteen routes (web group `API_ENDPOINTS.AUTO_DOWNLOADER`);
  each answers `501` with
  `{"error": "Auto-downloader: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
- **Settings still work:** `models.Settings.AutoDownloader` (`AutoDownloaderSettings`: provider,
  interval, enabled, download automatically, use debrid...) stays in `internal/database/models`,
  loads and saves with the app settings, and `PATCH /api/v1/settings/auto-downloader` still saves
  it. Nothing reads it. The feature flags `ViewAutoDownloader` and `ManageAutoDownloader` and
  their route rules stay.
- Plugins: `ctx.autoDownloader` (`run`, `runCheck`, `getSimulationResults`,
  `clearSimulationResults`, `getSettings`, `isEnabled`, `runNow`) and the three `$database`
  objects still have their functions; each throws
  "Auto-downloader: this feature is parked in Garceslab Anime".
- Debrid downloads no longer mark a queued auto-downloader item as downloaded (nothing queues
  them any more).
- The web shows the auto-downloader page and buttons as "Coming soon". The TV app never called
  these routes.

## TODO to bring it back

Future work: [#138](https://github.com/YTvictorworld/garceslab-anime-server/issues/138) (all parked features: [#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. Decide where it sends what it finds: debrid only, or also a torrent client (then bring the
   torrent clients back first, `internal/parked/torrentclients`).
2. Make it a module (`internal/modules/autodownloader`) implementing `contracts.AutoDownloader`:
   its timer as a job it starts and stops, the anime lists through the library module's contracts
   (per profile: the old code used one AniList collection, later the union of every profile's
   list), the providers through the torrent search, and settings read through the settings store
   passed in.
3. Own the three tables in its `infrastructure/` (move `models/` there) and fire the hooks again.
4. Clean up queued items after a scan through an event instead of a direct call from the scanner.
5. Make the routes answer again, give `ctx.autoDownloader` and the `$database` objects back to
   plugins, enable the web's page, and remove the auto-downloader from the parked list in
   `docs/architecture/overview.md`.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`):

- `internal/library/autodownloader/`: `autodownloader.go` (the loop, runs, candidates,
  simulation), `autodownloader_torrent.go` (fetching and normalizing torrents),
  `autodownloader_helpers.go`, `helpers.go`, `hook_events.go` (now in `contracts/`), `test.go`,
  tests (`autodownloader_test.go`, `comparison_test.go`, `settings_race_test.go`).
- `internal/handlers/auto_downloader.go` (the fifteen handlers, now in `webapi/`).
- `internal/database/db/autodownloader_item.go`, `internal/database/db_bridge/autodownloader_rule.go`
  and `autodownloader_profile.go` (the queries), the `AutoDownloaderRule`, `AutoDownloaderProfile`
  and `AutoDownloaderItem` models in `internal/database/models/models.go` (now in `models/`).
- The auto-downloader parts of `internal/core/app.go`, `modules.go`, `anilist.go` and
  `profiles.go`, `internal/library/autoscanner/autoscanner.go`, `internal/handlers/scan.go` and
  `settings.go`, `internal/debrid/client/download.go`, and `internal/plugin/other.go`,
  `database.go`, `scanner.go` and `app_context.go`.
- The web: `seanime-web/src/app/(main)/auto-downloader/`,
  `_features/anime-library/_containers/anime-auto-downloader-button.tsx`,
  `_hooks/autodownloader-queue-count.ts`, `_listeners/autodownloader.listeners.ts`,
  `_atoms/autodownloader.atoms.ts`.
