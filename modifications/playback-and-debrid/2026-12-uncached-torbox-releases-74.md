# Releases TorBox hasn't cached yet (#74)

Date: 2026-12
Files: `internal/debrid/client/finder.go`, `internal/debrid/debrid/pending_files.go`, `internal/debrid/torbox/torbox.go`, `internal/torrents/autoselect/autoselect.go`, `docs/architecture/debrid-stream-start.md`

## 2026-12 (debrid: releases TorBox hasn't cached yet, #74)

- **Uncached releases are added before their file list is known**
  (`internal/debrid/client/finder.go`, `stream.go`, `language_wait.go`, new
  `pending_files.go`; `internal/debrid/debrid/pending_files.go` (new);
  `internal/debrid/torbox/torbox.go`, `file_list.go`; `internal/torrents/autoselect/autoselect.go`,
  `track_select.go`): picking a release TorBox has no cache for failed after 10 s when TorBox
  couldn't read its metadata from the swarm ("torrent info timed out"), and nothing was added.
  Now the release is added and its episode file is chosen from the account's file list once
  TorBox has the metadata (10 min limit for a manual pick; the language wait's limit for "Wait
  for the release with my language", where it no longer drops the waited-for release). The
  manual pick's file choice moved to `chooseManualFile` unchanged (plus a bounds check on a
  chosen index), and its error log names the release instead of the provider's link. See
  `docs/architecture/debrid-stream-start.md`; tests in `client/pending_files_test.go`,
  `torbox/pending_files_test.go`, `autoselect/language_hints_test.go`.
