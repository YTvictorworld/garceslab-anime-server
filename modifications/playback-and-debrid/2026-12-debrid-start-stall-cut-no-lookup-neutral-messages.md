# Debrid stream start: stall cutoff, no useless metadata lookup, messages that don't name the service

Date: 2026-12
Files: `internal/modules/playback/domain/startpolicy.go`, `internal/modules/playback/application/debridstream/`, `internal/modules/debrid/contracts/pending_files.go`, `internal/modules/debrid/infrastructure/torbox/file_list.go`, `docs/architecture/debrid-stream-start.md`, `internal/modules/playback/README.md`

## 2026-12 (a stuck download stops at the stall, not after 10 minutes)

- **Stall cutoff for the wait for a file list** (`domain/startpolicy.go`: `FilesStall`,
  `DownloadSnapshot`, `FilesWaitGivesUp`; `debridstream/pending_files.go`, `start_ports.go`,
  `start_stream.go`; `debrid/contracts/pending_files.go`: `AddedTorrentStatusReader`;
  `torbox/file_list.go`: `AddedTorrentStatus`): a release added without its file list (not
  cached on the debrid service) was waited for during a fixed 10 minutes, however stuck its
  download was. Now the wait gives up when the download makes no progress for 45 s (a change of
  the downloaded fraction or bytes, of the seeders or of the service's state; TorBox reports
  them while its file list is still empty); the start goes through `stalled`, then `failed`,
  and the client reads "The download stopped: no progress for 45s (at 12%). Try another
  release.". A waited-for language release falls back at the stall. The ceiling is now 2 hours
  and only a safety net, so a slow download that keeps moving isn't cut (plan §4.6 bis). See
  `docs/architecture/debrid-stream-start.md`; tests in `domain/startpolicy_test.go`,
  `debridstream/pending_files_stall_test.go`, `torbox/pending_files_test.go`.

## 2026-12 (an uncached release picked by hand skips the ~10 s metadata lookup)

- **Straight to adding a release the service has no cache for** (`debridstream/finder.go`):
  a manual pick that the service had just reported as not cached was still looked up on the
  BitTorrent network for its file list (TorBox: about 10 s, almost never successful for a fresh
  release) before being added. Now it is added at once and its file is chosen from the
  account's list with the same rules. Services without an account file list, and auto-select's
  waited-for language release (its file choice and "same work?" check need the list), keep the
  lookup. The flow golden loses the three `GetTorrentInfo` calls of uncached picks, on purpose.
  See `docs/architecture/debrid-stream-start.md`; tests in `debridstream/skip_lookup_test.go`.
