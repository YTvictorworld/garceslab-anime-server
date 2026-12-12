# Online streaming, the manga reader and torrent clients are parked, keeping what is used (#159)

Date: 2026-12
Files: `internal/parked/onlinestream/`, `internal/parked/manga/`, `internal/parked/torrentclients/`, `internal/parked/autodownloader/`, `internal/onlinestream/` (removed), `internal/manga/` (reader removed; lists and entries kept), `internal/torrent_clients/` (removed), `internal/library/autodownloader/` (removed), `internal/handlers/`, `internal/core/`, `internal/plugin/`, `internal/library/fillermanager/`, `internal/library/autoscanner/`, `internal/database/db/`, `internal/database/db_bridge/`, `internal/database/models/models.go`, `internal/host/`, `internal/archtest/`, `codegen/`, `seanime-web/src/`

## 2026-12 (refactor step S-16a, #159)

Online streaming, the manga reader and torrent clients (with the auto-downloader) are switched off,
split by what the TV app and the web really use (owner's decision): what a normal screen calls by
itself, or what is AniList data, stays; the rest is parked.

- **Kept** (Seanime code): the manga lists and entries, which are AniList data: `internal/manga`
  keeps `collection.go`, `manga_entry.go` and their hooks, and `internal/handlers/manga.go` keeps
  the AniList collection, raw collection and tags, list search, manga collection, entry, entry
  details and progress routes (the TV's My Lists loads the raw collection on every start).
- **Parked, with the old code under the git tag `before-parking`:** online streaming
  (`internal/parked/onlinestream`), the manga reader (`internal/parked/manga`: chapters, pages,
  sources, preferences, source refresh, latest chapter numbers, server downloads, the built-in
  "Local" provider), torrent clients (`internal/parked/torrentclients`) and the auto-downloader
  (`internal/parked/autodownloader`). Each skeleton keeps the route types and hook events with the
  same names and JSON, a switched-off implementation and the same routes answering `501
  feature_parked`, except two online streaming routes the TV's Online tab calls by itself (episode
  list, mapping), which answer an empty result (owner's decision). See each `README.md`.
- **Tables** move to `internal/parked/<x>/models` (`onlinestream_mappings`, `manga_mappings`,
  `chapter_download_queue_items`, `local_torrents`, `auto_downloader_rules`,
  `auto_downloader_profiles`, `auto_downloader_items`) and stay migrated in `seanime.db`:
  `internal/host` passes them to the database (`db.Options.ExtraModels`, new). Settings
  (`library.enableOnlinestream`, `manga`, `torrent`, `autoDownloader`) keep loading and saving.
- **Plugins:** the functions of the parked parts still exist and throw "<feature>: this feature is
  parked in Garceslab Anime"; their hooks still exist and never fire. The plugin type definitions
  keep the same declarations.
- **Web** (Seanime code): no more automatic calls to parked routes (manga source preferences and
  source refresh on every page, latest chapter numbers on Home, the auto-downloader queue on every
  page, an anime's auto-downloader rules); the Manga, Auto Downloader and Torrent list sidebar
  entries, the Manga, Online Streaming and Torrent Client settings tabs, the online streaming tab of
  the anime page, the chapter list of a manga entry, the auto-downloader button and the torrent
  client download buttons show "Coming soon".
- **Architecture test:** a parked skeleton's `contracts/` may have sub-packages (so a type can keep
  an old generated prefix, `ChapterDownloader_DownloadID`). **Codegen:** prefix rows for the four
  skeletons and their models; the legacy rows of the deleted packages are removed. The generated
  TypeScript types don't change.
