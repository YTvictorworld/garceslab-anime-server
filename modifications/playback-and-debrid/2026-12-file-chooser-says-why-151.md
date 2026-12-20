# The file chooser says why a release's files can't be listed (#151)

Date: 2026-12
Files: `internal/modules/debrid/infrastructure/torbox/file_list.go`, `internal/modules/debrid/infrastructure/torbox/torbox.go`, `internal/modules/playback/contracts/file_previews.go`, `internal/modules/playback/application/debridstream/previews.go`, `internal/modules/playback/application/debridstream/previews_error.go`, `internal/torrentstream/previews.go`, `internal/torrentstream/previews_error.go`, `internal/torrentstream/client.go`, `internal/modules/debrid/webapi/debrid.go`, `internal/modules/playback/webapi/torrentstream.go`, `internal/shared/httpx/`, `docs/features/file-chooser-errors.md`

## 2026-12 (file chooser: the reason of a failed file list, #151, sub-issue #343)

- **The file list routes answer a machine code** (`internal/modules/debrid/webapi/debrid.go`,
  `internal/modules/playback/webapi/torrentstream.go`; `internal/modules/playback/contracts/file_previews.go`;
  `internal/modules/playback/application/debridstream/previews.go`, `previews_error.go`;
  `internal/torrentstream/previews.go`, `previews_error.go`, `client.go`): Seanime answered a
  failed file list (`POST /api/v1/debrid/torrents/file-previews`,
  `POST /api/v1/torrentstream/torrent-file-previews`) with a bare text, so the TV showed "No
  files found inside this release" also for a release the debrid service hasn't cached yet, which
  can still be played. The answer keeps its status (500) and text, and adds `errorCode`
  (`FILE_LIST_PENDING`, `DEBRID_ERROR`, `TORRENT_ERROR`, `INVALID_TORRENT`), `retryable` and, for
  `FILE_LIST_PENDING`, `details.canStartWithoutFile`. The text for a release that isn't cached
  yet says so and suggests auto-select or a start without a file; no text names the debrid
  service. A release without a video file answers `{"data": []}` instead of `{}`. The magnet
  link error of the torrent stream route is now redacted too (#278).
- **TorBox: an outage is not "not available yet"** (`internal/modules/debrid/infrastructure/torbox/file_list.go`,
  `torbox.go`): a failed swarm lookup was marked "file list not available yet" whatever the
  cause, so an outage or an invalid key reached the TV as "not cached yet, use auto-select" and
  the stream start added the release and waited. Only a timeout or TorBox's own failure answer
  (HTTP 200, `"success": false`) is "not available yet" now; 401/403 (also on the cache check)
  say "not authenticated"; 5xx and connection errors are returned as they are. Tests in
  `file_list_errors_test.go`, `pending_files_test.go`.
- **Torrent streaming: the file chooser waits 30 s for the metadata** (`internal/torrentstream/previews.go`,
  `previews_error.go`): below the TV's request timeout (45 s), so the TV gets the reason; a stream
  start still waits a minute.
- **Torrent streaming: a shared torrent is dropped only by its last waiter** (`internal/torrentstream/client.go`,
  `previews.go`): the torrent client returns the same torrent for a hash already added, so a file
  chooser that gave up dropped the torrent a stream start on the same release was waiting for
  (and the other way round), and the file chooser dropped it after reading the list even if a
  start used it. Callers waiting for the metadata are counted per hash; only the last one to
  give up drops it. Dropping the excess torrents when one is added now spares any torrent
  someone still waits for (a start of another release lost its torrent when the file chooser
  loaded a list). The file chooser no longer drops a loaded torrent at once; a torrent only it
  added is dropped after 3 minutes unused (`AddTorrentForPreview`), unless a start or auto-select
  took it or someone waits for it. What is remembered per hash is forgotten as soon as the client
  no longer holds the torrent (a playback stop, a shutdown), so a release played earlier is cleaned
  up when only the file chooser opens it again, the state stays bounded, and a shutdown stops
  every pending cleanup; a dropped torrent's folder is removed before the hash can be added again.
  Tests in `shared_torrent_test.go` (an offline torrent client, a fake clock for the idle cleanup).
- **Error answers can carry a machine code** (`internal/shared/httpx/coded_error.go`,
  `response.go`): an error implementing `httpx.Coded` (a module's own type, such as
  `FilePreviewsError`, or `httpx.CodedError`) also writes the structured error fields of #14
  (`errorCode`, `retryable`, `details`) and, with `StatusCoded`, its status; any other error
  answers exactly as before.
- See `../../docs/features/file-chooser-errors.md`; tests in
  `internal/modules/playback/application/debridstream/previews_error_test.go`,
  `internal/torrentstream/previews_error_test.go`,
  `internal/modules/playback/contracts/file_previews_test.go`,
  `internal/shared/httpx/coded_error_test.go`, `internal/torrentstream/shared_torrent_test.go`.
