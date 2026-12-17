# AniList data with missing parts no longer crashes the request that reads it (#193)

Date: 2026-12
Files: `internal/modules/catalog/contracts/anilist/collection_helper.go`, `internal/modules/catalog/contracts/anilist/media_helper.go`, `internal/modules/catalog/contracts/anilist/manga.go`, `internal/catalog/anilistapi/list.go`, `internal/modules/catalog/contracts/anilist/helpers_characterization_test.go`, `internal/catalog/anilistapi/list_characterization_test.go`, `docs/development/testing.md`

## 2026-12 (nil-safe AniList helpers, #193)

- **Title helpers** (`media_helper.go`, `manga.go`): `HasEnglishTitle`, `HasRomajiTitle` and
  `HasSynonyms` of `BaseAnime`, `CompleteAnime` and `BaseManga` read `m.Title` without a check,
  so `GetAllTitles`, `GetMainTitles` and their `Deref` versions panicked on a media without a
  title (or a nil media). They now return false, and the title helpers return no titles.
- **Episode counts** (`media_helper.go`): `GetCurrentEpisodeCount` and `GetTotalEpisodeCount`
  (and `BaseAnime.GetTotalEpisodeCountOrNil`) panicked on a nil media; they return the
  documented "unknown" value (-1, or nil).
- **Collections** (`collection_helper.go`): `AnimeCollection.FindAnime` and `GetAllAnime`
  panicked without a `MediaListCollection`; `AnimeCollectionWithRelations.FindAnime` and
  `GetAllAnime` panicked on a nil collection too. They now find nothing and return an empty list.
- **Missed sequels** (`ListMissedSequels` in `internal/catalog/anilistapi/list.go`): a sequel
  without a status was dereferenced; the recovered panic failed the whole "sequels you missed"
  row. Such a sequel is now skipped and the others are still suggested.
- **Tests:** `TestCharAnimeCollectionHelpers`, `TestCharAnimeCollectionWithRelationsHelpers`,
  `TestCharBaseAnimeHelpers`, `TestCharCompleteAnimeHelpers`, `TestCharListEntryAndMangaHelpers`
  and `TestCharListMissedSequels` (they locked the panics). See
  `../../docs/development/testing.md`.
