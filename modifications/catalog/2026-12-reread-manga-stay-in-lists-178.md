# A manga being reread stays in the lists when nothing is in "Reading" (#178)

Date: 2026-12
Files: `internal/manga/collection.go`, `internal/manga/collection_test.go`

## 2026-12 (reread manga with nothing in "Reading", #178)

- **The "Rereading" list becomes the "Reading" list** (`NewCollection`, `internal/manga/collection.go`):
  Seanime merged the REPEATING list into the CURRENT one only when a CURRENT list existed, and
  removed the REPEATING list in any case, so a manga you were rereading vanished from the manga
  lists when nothing was in "Reading". Now, as for anime in #163, a copy of the list with the
  CURRENT status and type is added; the entries keep their real status (REPEATING) and nothing
  is changed on AniList. With at least one manga in "Reading", the reread ones are merged into
  it, as before. Regression test: `TestNewCollectionRepeatingOnly` in `collection_test.go`
  (fails before the fix, passes after), with `TestNewCollectionRepeatingMergedIntoCurrent` and
  `TestNewCollectionEmptyRepeating` locking the unchanged cases.
