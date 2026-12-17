# The country filter of the anime search works (#188)

Date: 2026-12
Files: `internal/catalog/anilistapi/list.go`, `internal/catalog/anilistapi/list_characterization_test.go`, `internal/testutil/anilistfixture/client_mock.go`, `docs/development/testing.md`

## 2026-12 (anime search country filter, #188)

- **Anime search query** (`ListAnimeM` in `internal/catalog/anilistapi/list.go`, the web's anime
  search): Seanime sent a `countryOfOrigin` variable with the generated `ListAnime` query, which
  neither declares nor uses it, so AniList ignored it and filtering by country did nothing. The
  search now sends `ListAnimeQuery`: the generated query with `$countryOfOrigin: CountryCode`
  declared and passed to `media(...)`, built from the generated document so the fields and the
  answer type stay the same. As before, only the filters that are set are sent: a search without
  a country sends no country variable.
- **Generated client left as it is:** `queries/anime.graphql` and `client_gen.go` were not
  changed (they can only be regenerated with AniList's schema, `scripts/anilist-gqlgen.sh`).
  Adding the variable there would give the generated `ListAnime` method a country argument that
  it sends as `null` when unset; whether AniList treats an explicit `null` like a missing filter
  could not be checked without the real API (the generated client already avoids sending
  `isAdult: null`). The plugins' "list anime" call (the generated method) still has no country
  filter.
- **Fixture client** (`internal/testutil/anilistfixture/client_mock.go`): recognizes the new
  query like the generated one (the fixtures ignore the country).
- **Test:** `TestCharListAnimeM` checks the query declares and uses the variable and is
  otherwise the generated one. See `../../docs/development/testing.md`.
