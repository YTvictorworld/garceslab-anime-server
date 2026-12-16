# The AniList cache no longer reads your list while the server changes it (#181)

Date: 2026-12
Files: `internal/platforms/shared_platform/cachelayer.go`, `internal/platforms/shared_platform/cachelayer_collection_race_test.go`, `internal/platforms/shared_platform/cachelayer_test.go`, `docs/development/testing.md`

## 2026-12 (the AniList cache no longer reads your list while the server changes it, #181)

- **AniList cache layer** (`internal/platforms/shared_platform/cachelayer.go`): after fetching
  the anime list, the manga list or the anime list with relations, the cache layer returned it
  and, in a background goroutine, walked it to remember which media are in the collection. The
  caller (the AniList platform) changes that same list right away: it merges the custom source
  entries, removes the custom lists and, for manga, the novels. The race detector reported it on
  every list refresh. The media ids are now read before the list is returned (a loop over the
  lists, no request), so no goroutine keeps a reference to it.
- **Tests:** `cachelayer_collection_race_test.go` checks that the ids are tracked before the
  call returns and changes the list at once, as the platform does (it failed 5 of 5 times
  before). The test client of `cachelayer_test.go` answers the collection with relations.
