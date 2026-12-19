# Debrid stream start: stall cutoff, no useless metadata lookup, messages that don't name the service

Date: 2026-12
Files: `internal/modules/playback/domain/startpolicy.go`, `internal/modules/playback/domain/clienttext.go`, `internal/modules/playback/application/debridstream/`, `internal/modules/debrid/contracts/pending_files.go`, `internal/modules/debrid/infrastructure/torbox/file_list.go`, `docs/architecture/debrid-stream-start.md`, `docs/features/subtitle-autoselect.md`, `internal/modules/playback/README.md`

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

## 2026-12 (stream start messages don't name the debrid service)

- **Neutral client texts** (`domain/clienttext.go`: `ClientText`; `debridstream/client_text.go`,
  `start_stream.go`, `start_run.go`, `pending_files.go`, `language_wait.go`, `previews.go`):
  the TV and the web read "Waiting for TorBox to find the release's files…" and "Waiting for
  TorBox to prepare the Spanish release… 37%", and provider errors such as "torbox: Failed to
  add torrent: Post "https://api.torbox.app/…"" in the "Failed to …" statuses, the player's
  abort reason, an awaited start's HTTP answer, the step reasons and the file list's error.
  Now they read "Waiting for the release's files…", "Downloading the Spanish release… 37%" and
  "debrid service: Failed to add torrent: Post "(link)"": no service name, no link. The
  server's logs keep the names. Both characterization goldens change only in these texts, on
  purpose. See `docs/architecture/debrid-stream-start.md`; tests in `domain/clienttext_test.go`,
  `debridstream/client_text_test.go`.

## 2026-12 (review of #289: a file picked by hand keeps the lookup)

- **The skipped lookup no longer applies to a pick with a chosen file**
  (`debridstream/finder.go`): the chosen index is a position in the previews' file list, and
  the account's list can come in another order, so the wrong episode could play. Such a pick
  keeps the lookup (remembered from the previews, so it costs nothing). Test
  `TestManualSelection_UncachedPackWithChosenFileKeepsTheLookup` in
  `debridstream/skip_lookup_test.go`.

## 2026-12 (review of #289: no false stalls)

- **Speed, peers and slow phases** (`domain/startpolicy.go`: `DownloadSnapshot.Speed`, `Peers`,
  `SlowPhase`, `FilesSlowPhaseStall`; `debrid/contracts/pending_files.go`; `torbox/file_list.go`):
  a download speed above zero and a change of peers now count as progress (a big pack's
  fraction can move slower than 45 s per percent), and fetching the metadata or processing the
  finished download (100 %, no file list yet) gets 5 minutes instead of 45 s. Tests in
  `domain/startpolicy_test.go`, `debridstream/pending_files_stall_test.go`,
  `torbox/pending_files_test.go`.

## 2026-12 (review of #289: the server's log keeps the service's name)

- **Neutral texts only for clients** (`debridstream/start_stream.go`, `start_run.go`): the
  "Failed to get stream URL" and "player couldn't prepare the stream" log lines and the step
  reasons (which reach the log) had lost the service's name too. They now keep the redacted
  error; `domain.ClientText` is applied only to the client's statuses, the player's abort
  reason and an awaited start's answer (`failure()`). Tests in
  `debridstream/client_text_test.go`.

## 2026-12 (review of #289: only whole service names are replaced)

- **No mangled release names or paths** (`domain/clienttext.go`): "Show.TorBox.Edition" or
  "/data/torbox-cache/" in an error became "debrid service". Now only a whole word, a
  service's host and links are replaced. Tests in `domain/clienttext_test.go`.

## 2026-12 (review of #289: the download's progress while the files are awaited)

- **"Downloading… 37%"** (`debridstream/pending_files.go`, `start_stream.go`): while a release
  added without its file list downloads, the client only saw "Waiting for the release's
  files…" for minutes. Now each read that reports the download sends its percentage, without
  the service's name. Test `TestManualSelection_UncachedDownloadShowsItsProgress` in
  `debridstream/pending_files_stall_test.go`.

## 2026-12 (review of #289: the ceiling and the TV's viewer sessions)

- **Documented** (`docs/architecture/debrid-stream-start.md`): a TV viewer session ends after
  15 minutes without requests, which cancels its start, so the 2 h ceiling applies mostly to
  the web and plugins. No code change.

## 2026-12 (final review of #289: weak signs alone don't keep a dead download waiting)

- **No-data limit** (`domain/startpolicy.go`: `DownloadSnapshot.Advanced`,
  `StartPolicy.FilesNoDataLimit`; `debridstream/pending_files.go`): peers or seeders coming and
  going, or a moment of speed, reset the 45 s window, so a dead torrent whose peer count
  oscillated waited for the 2 h ceiling. Now, when no byte, fraction or state moves for 10
  minutes, the wait gives up anyway. Tests in `domain/startpolicy_test.go` and
  `debridstream/pending_files_stall_test.go`.

## 2026-12 (final review of #289: two-word names and hosts without a scheme)

- **More neutral texts** (`domain/clienttext.go`): "Real Debrid" or "All Debrid" written in two
  words, and a service's host with a path but no scheme ("api.torbox.app/v1/…"), are replaced
  too. Tests in `domain/clienttext_test.go`.
