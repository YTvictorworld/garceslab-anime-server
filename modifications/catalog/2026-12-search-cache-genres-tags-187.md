# Searches with a genre or tag are answered from the search cache again (#187)

Date: 2026-12
Files: `internal/catalog/anilistapi/list.go`, `internal/catalog/anilistapi/list_characterization_test.go`, `docs/development/testing.md`

## 2026-12 (search cache keys with genres and tags, #187)

- **Search cache keys** (`ListAnimeCacheKey`, `ListMangaCacheKey` in
  `internal/catalog/anilistapi/list.go`, used by the web's anime and manga search pages for a
  10-minute in-memory cache): genres and tags are `[]*string` and were printed with `%v`, i.e.
  as pointer addresses, so the same search got a new key every time: a search with a genre or a
  tag always asked AniList again. The keys now print the values (`[Action]`, `[Isekai]`). Keys
  without genres or tags are unchanged. Regression test: `TestCharListCacheKeys`. See
  `../../docs/development/testing.md`.
