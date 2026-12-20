# Adding a debrid torrent or listing a release's files without an anime answers 400, not 500 (#209)

Date: 2026-12
Files: `internal/handlers/debrid.go`, `internal/handlers/torrentstream.go`, `internal/handlers/missing_media_test.go`

## 2026-12 (requests without "media", #209)

- **A missing "media" is a 400 with a plain message** (`internal/handlers/debrid.go`,
  `internal/handlers/torrentstream.go`): Seanime's debrid "add torrent" route read the media's
  ID without checking that the request had one, so a hand-made request without `media` (the TV
  and the web always send it) panicked, and Echo answered 500 "Internal Server Error". The two
  file-preview routes (debrid and torrent streaming) had the same pattern. All three now answer
  400 "media is required: the request doesn't say which anime it is for" before doing anything;
  requests with a media behave as before. Regression test: `TestRoutesWithoutMediaAnswer400` in
  `missing_media_test.go` (500 before the fix, 400 after).
