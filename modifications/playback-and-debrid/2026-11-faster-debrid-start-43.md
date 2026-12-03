# Faster debrid stream start (#43)

Date: 2026-11
Files: `internal/debrid/torbox/torbox.go`, `internal/torrents/analyzer/analyzer.go`, `internal/debrid/client/stream.go`, `internal/torrents/autoselect/autoselect.go`, `docs/architecture/debrid-stream-start.md`

## 2026-11 (faster debrid stream start, #43)

- **TorBox file lists from the cache** (`internal/debrid/torbox/torbox.go`, new
  `file_list.go`): the instant-availability check's `checkcached?format=list&list_files=true`
  answer is kept per info hash (30 min; "not cached" 2 min) and `GetTorrentInfo` answers from
  it, or from one `checkcached` call; `torrentinfo` (swarm lookup) is only a fallback, with
  `timeout=8`, `use_cache_lookup=true` and a 10 s limit (was 15 s / 30 s). The instant
  availability result is keyed by the hash as the caller gave it (case-insensitive match).
- **TorBox file IDs** (`torbox.go`, `cached_link.go`): a file's ID is its path in the torrent
  (was its base name), and it is mapped to TorBox's file id by path, then name and size, never
  by position. Base names from older callers still work. The link step reuses the torrent it
  just fetched instead of fetching it again.
- **Torrent analyzer** (`internal/torrents/analyzer/analyzer.go`): with `ForceMatch` it no
  longer fetches the AniList prequel/sequel tree nor runs the matcher, whose result was
  overwritten by the forced media (one rate-limited request per related entry, tens of seconds
  for a long franchise). Without `ForceMatch` nothing changes.
- **Timing log** (`internal/debrid/client/stream.go`, `finder.go`, new `start_timings.go`;
  `internal/torrents/autoselect/autoselect.go`, `file_selection.go`, new `timings.go`): one INFO
  line per debrid stream start with each step's duration (search, cache check, file list,
  analyze, probe, add, link, total), no names or links. The auto-select status shows the
  selected file's base name. See `docs/architecture/debrid-stream-start.md`; tests in
  `torbox/file_list_test.go`, `analyzer/force_match_test.go`,
  `autoselect/debrid_fast_start_test.go`, `client/start_timings_test.go`.
