# Completed and paused anime leave the schedule; rewatched anime stay in the library lists (#158, #163)

Date: 2026-12
Files: `internal/catalog/anime/schedule.go`, `internal/catalog/anime/collection.go`, `internal/catalog/anime/schedule_playlist_characterization_test.go`, `internal/catalog/anime/collection_characterization_test.go`, `docs/development/testing.md`

## 2026-12 (refactor step S-17a, fixes found by the characterization tests of #170)

- **The schedule** (`GetScheduleItems`, `schedule.go`): Seanime left out only Dropped anime, so
  anime you finished or put on hold still showed up in the airing calendar on the TV and the web.
  Completed and Paused anime are left out now too (owner's decision in #158). Locked by the table
  test `TestCharGetScheduleItemsByListStatus`, one row per list status.
- **Rewatching with nothing in "Watching"** (`hydrateCollectionLists`, `collection.go`): Seanime
  turned the "Rewatching" list into the "Watching" list by changing only its type; its status
  stayed REPEATING, so the filter that removes the "Rewatching" list removed it as well, and the
  anime vanished from the library lists and from "Continue watching". The new "Watching" list is
  now a copy with the CURRENT status and type (#163). With at least one anime in "Watching" the
  rewatched ones were already merged into it, as they still are. Regression test:
  `TestCharNewLibraryCollectionRepeatingOnly` (fails before the fix, passes after).
