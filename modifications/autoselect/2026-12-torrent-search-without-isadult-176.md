# Torrent search no longer fails when the anime has no "isAdult" field (#176)

Date: 2026-12
Files: `internal/torrents/torrent/search.go`, `internal/torrents/torrent/repository_test.go`

## 2026-12 (torrent search without "isAdult", #176)

- **A missing "isAdult" counts as false** (`internal/torrents/torrent/search.go`): Seanime
  dereferenced the media's `isAdult` without checking it, so a search for a media without the
  field (a hand-made request; the TV and the web always send it) panicked, and the recovered
  panic answered 500 "fatal error occurred". The search now treats a missing value as `false`;
  a present value is passed on as before. Regression test: `TestSearchAnimeMediaWithoutIsAdult`
  in `repository_test.go` (fails before the fix, passes after).
