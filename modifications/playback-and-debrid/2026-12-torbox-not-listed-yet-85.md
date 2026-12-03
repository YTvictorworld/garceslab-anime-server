# TorBox: a just-added torrent not listed yet (#85)

Date: 2026-12
Files: `internal/debrid/torbox/cached_link.go`

## 2026-12 (TorBox: a just-added torrent not listed yet, #85)

- **Polls again on 404** (`internal/debrid/torbox/cached_link.go`, `torbox.go`): right after
  `createtorrent`, TorBox can answer `mylist?id=` with 404 `ITEM_NOT_FOUND` for a moment. The
  subtitle and length check of auto-select treated that as a final error and gave up after
  1–2 s, which also left the "is it the same work?" check without a length. A 404 there now
  counts as "not listed yet" and is polled again (up to 6 times, every 0.5 s); other errors
  still fail at once. HTTP errors from TorBox are now a typed error with the same message as
  before. Tests in `torbox/cached_link_test.go`.
