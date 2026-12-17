# The anime model splits from the library entries, so releases no longer loops through local files

Date: 2026-12
Files: `internal/catalog/anime/`, `internal/library/entries/`, `internal/modules/catalog/contracts/anime/`, `internal/modules/catalog/README.md`, every package that imported `internal/catalog/anime` (`internal/torrents/`, `internal/debrid/client/`, `internal/torrentstream/`, `internal/directstream/`, `internal/handlers/`, `internal/plugin/`, `internal/core/`, `internal/database/db_bridge/`, `internal/library/`, `internal/playlist/`, `internal/parked/autodownloader/`, …), `codegen/internal/type_prefixes.go`, `codegen/generated/`, `seanime-web/src/api/generated/types.ts`, `internal/extension_repo/goja_plugin_types/app.d.ts`, `docs/architecture/overview.md`, `docs/development/testing.md`, `internal/profiles/HOOKS.md`, `AGENTS.md`

## 2026-12 (the anime model and the library entries, refactor step S-17b, phase 4)

- **The model is split by whether it needs a `LocalFile`.** `internal/catalog/anime` (moved out
  of `internal/library/anime` in S-17a) still imported `internal/releases/localfile`, while the
  torrent and debrid code imported the model. Now (all three keep `package anime`):
  - the auto-select and auto-downloader profile types (`AutoSelectProfile`,
    `AutoDownloaderRule`, `AutoDownloaderProfile`, …) are a catalog contract,
    `internal/modules/catalog/contracts/anime`: they need only the standard library;
  - `NormalizedMedia` and the schedule items (with their caches and `AnimeScheduleItemsEvent`)
    stay in `internal/catalog/anime`: no `LocalFile`, but they use legacy packages
    (`anilistapi`, `customsource`, `hook`);
  - everything that holds or needs a `LocalFile` moves to `internal/library/entries`: the
    `Episode` (its `LocalFile`, `FileMetadata` and `Type` fields), the entries, download info,
    episode collections, the library collection, missing and upcoming episodes and the
    playlists. They belong to `library` and join that module in S-17c.
- No catalog package imports `internal/releases/localfile` any more. `torrents/autoselect` and
  `debrid/client` import the model only through the contract. The torrent availability monitor
  and the torrent search still import `internal/library/entries`, because they work on
  `Episode`, which carries a `LocalFile` in its Go fields and in its TypeScript type
  (`Anime_Episode.localFile`); splitting it would change the API.
- The TypeScript types keep their names (a codegen prefix row gives `contracts/anime` the
  `Anime_` prefix); only file paths in comments and the order of declarations changed in the
  generated files. Nothing changes for the user. The characterization tests moved with the code
  they test and only changed in imports: the schedule/`NormalizedMedia` ones stay in
  `internal/catalog/anime` (with their own copy of the in-memory AniList builders), the
  profile one went to the contract, the playlist and missing-episodes cache ones to
  `internal/library/entries`. See `docs/architecture/overview.md`.
