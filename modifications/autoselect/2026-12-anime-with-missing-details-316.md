# Torrent search previews and episode lists work when the anime has missing details (#316)

Date: 2026-12
Files: `internal/library/entries/episode.go`, `internal/library/entries/entry_download_info.go`, `internal/torrentstream/collection.go`, `docs/development/testing.md`

## 2026-12 (anime with missing details, #316)

- **A missing format counts as "not a movie"** (`internal/library/entries/episode.go`): Seanime
  dereferenced the media's format in `NewEpisode` and `NewSimpleEpisode`, so a media without it
  (a hand-made request such as `media: {id: 21}`, a plugin, a custom source) panicked. In a torrent
  search every preview panicked; the panic was recovered and the preview dropped, so the search
  showed torrents without previews. Both now use the nil-safe `IsMovie()`; real AniList data gets
  the same result as before. Tests: `TestSearchAnimePreviewsWithMediaOnlyID`
  (`internal/torrents/torrent/search_missing_media_fields_test.go`) and
  `TestNewEpisodeWithMediaOnlyID` (`internal/library/entries/missing_media_fields_test.go`).
- **A missing status counts as released and not finished**
  (`internal/library/entries/entry_download_info.go`): the episode list for downloading and
  streaming (also built for plugins) dereferenced the status three times. Test:
  `TestNewEntryDownloadInfoWithoutMediaStatus`.
- **The streaming section skips an anime without a status in both passes**
  (`internal/torrentstream/collection.go`): the first pass already skipped it, the second
  dereferenced it and the recovered panic dropped the whole section. Test:
  `TestHydrateStreamCollectionSkipsMediaWithoutStatus`
  (`internal/torrentstream/collection_missing_status_test.go`). See
  [the testing notes](../../docs/development/testing.md#anime-with-missing-details-316).
