# Manga reader (parked)

**Parked** in refactor step S-16a (#51): the reading side of manga is switched off, with only this
skeleton and its tables left. Nobody reads manga in Garceslab Anime yet (there is no web or mobile
reader app for it), but it will be **one of the first features brought back** after the four
priorities.

**Not parked:** the manga *lists and entries*, which are AniList data. The TV's My Lists and the
web's My Lists and Discover call them by themselves, so they stay in `internal/manga`
(`collection.go`, `manga_entry.go`, their hooks) and `internal/handlers/manga.go`:
`/api/v1/manga/anilist/collection`, `/anilist/collection/raw` (+ `/tags`), `/anilist/list`,
`/collection`, `/entry/{id}`, `/entry/{id}/details` and `/update-progress`.

## What it did

- Manga provider extensions (and a built-in "Local" provider reading a folder of the server) gave
  the chapters of a manga and the pages of a chapter; the server cached them, proxied the images,
  matched the AniList manga to the manga on a source (by hand if needed, `manga_mappings` table),
  kept a preferred source per manga (preferences), refreshed sources in the background ("source
  refresh"), computed the latest chapter number of each manga, and downloaded chapters to the
  server with a queue (`chapter_download_queue_items` table).
- Routes: 18 under `/api/v1/manga` (preferences, source refresh, latest chapter numbers, refetch
  chapter containers, empty the entry cache, chapters, pages, downloaded chapters, manual search,
  mapping preview/save/get/remove, local page) and the 9 download routes (download data, download
  chapters, downloads list, delete, queue get/start/stop/clear/reset).
- Plugins: `$manga.getDownloadedChapters`, `refreshChapters`, `emptyCache`,
  `getChapterContainer`, `getProviders`, and six hooks (chapter containers, downloaded chapter
  containers, latest chapter numbers map, download map).

## What is left

- `models/`: `ChapterDownloadQueueItem` and `MangaMapping` (tables `chapter_download_queue_items`
  and `manga_mappings` in `seanime.db`), registered by `internal/host` with the app database, so
  the tables and their data stay. `MangaChapterContainer` is kept too; the old code never migrated
  it.
- `contracts/`: the `Reader` interface a new implementation must offer, the route types
  (`ChapterContainer`, `PageContainer`, preferences, source refresh, download data and list, ...)
  and the six hook events, with the same names and JSON, so the generated types `Manga_*` and the
  plugin type definitions don't change. `contracts/downloader` keeps `DownloadID` in its own package
  so its type keeps the name `ChapterDownloader_DownloadID`.
- `module.go`: the switched-off implementation (`Reader()` returns `ErrParked`) and the module
  `internal/host` lists, which mounts the routes.
- `webapi/manga.go` (joins the web's `API_ENDPOINTS.MANGA` group, next to the AniList routes that
  stay) and `webapi/manga_download.go` (`API_ENDPOINTS.MANGA_DOWNLOAD`): the same 27 routes; each
  answers `501` with
  `{"error": "Manga reader: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
- The manga settings still load and save. The web no longer calls the reader's routes by itself
  (source preferences, source refresh, latest chapter numbers); its Manga page, the Manga settings
  tab and the chapter list of a manga entry show "Coming soon". The plugin functions above still
  exist and throw; the hooks still exist and never fire.

## TODO to bring it back

Future work: [#141](https://github.com/YTvictorworld/garceslab-anime-server/issues/141) (all parked features: [#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. **Choose a manga source** (an extension, a self-hosted server like Komga/Kavita, or local files):
   the owner hasn't picked one yet, and everything else depends on it.
2. Make it a module (`internal/modules/manga` or `reading`): `contracts.Reader` here becomes its
   contract; the source adapter goes in `infrastructure/`, with the image proxy and caches;
   chapters, preferences and source refresh in `application/`, with tests that don't need a
   network.
3. Keep the manga lists and entries in the catalog/library modules (S-17) and ask them through
   their contracts; reading progress goes through the library module.
4. Move `models/` into the module's `infrastructure/`, and decide whether server downloads are
   needed at all (the TV app downloads chapters to the device).
5. Make the routes answer again, bring back the plugin functions and hooks, enable the web's Manga
   entry points, coordinate with the TV app (its manga screens are parked there too), and remove
   manga from the parked list in `docs/architecture/overview.md`.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`):

- `internal/manga/`: `chapter_container.go`, `chapter_container_helpers.go`,
  `chapter_container_mapping.go`, `chapter_page_container.go`, `download.go`, `downloads.go`,
  `preferences.go`, `source_refresh.go`, `repository.go` (the types are now in `contracts/`), the
  hook events now in `contracts/hook_events.go`, `downloader/` (the queue), `providers/` (the
  built-in "Local" provider), tests.
- `internal/handlers/manga.go` (the 18 parked handlers, now in `webapi/manga.go`) and
  `internal/handlers/manga_download.go` (now `webapi/manga_download.go`);
  `internal/database/db/manga.go`, `chapter_downloader_queue.go`; the models in
  `internal/database/models/models.go`.
- `internal/core/app.go` (`MangaRepository`), `modules.go` (`MangaDownloader`, settings refresh),
  `extensions.go` (the built-in Local provider), `internal/plugin/manga.go`,
  `internal/plugin/app_context.go`.
- The web: `seanime-web/src/app/(main)/manga/` (reader, chapter list, downloads, preferences sync).
