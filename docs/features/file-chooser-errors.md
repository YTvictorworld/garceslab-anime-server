# File chooser errors
<!-- summary: Why a release's file list can't be shown: the machine codes (errorCode, retryable, details) of the file chooser routes, and what clients do with each -->

When you pick a release by hand, the web and the TV ask the server for its files and show them in
a file chooser. Before, any failure came back as a bare text and the TV said "No files found
inside this release", also for a release the debrid service simply hasn't cached yet, which can
still be played (#151). Now the answer tells why, with a machine code clients can act on.

No answer names the debrid service the server uses (the owner's rule: the texts go through the
same filter as the stream start's, `domain.ClientText`).

## The routes

- `POST /api/v1/debrid/torrents/file-previews` (debrid streaming)
- `POST /api/v1/torrentstream/torrent-file-previews` (torrent streaming)

Both take `{torrent, episodeNumber, media}`.

## The answers

| Case | Status | Body |
|---|---|---|
| The release's files | 200 | `{"data": [ …files… ]}` |
| The release holds no video file | 200 | `{"data": []}` (before: `{}`) |
| The file list couldn't be read in time | 500 | `errorCode: "FILE_LIST_PENDING"`, `retryable: true`, `details.canStartWithoutFile` |
| The debrid service failed (down, rate limit, not signed in, not set up) | 500 | `errorCode: "DEBRID_ERROR"`, `retryable` (false when not signed in or not set up) |
| The torrent client failed (torrent streaming) | 500 | `errorCode: "TORRENT_ERROR"`, `retryable: true` |
| The release can't be used (no torrent, its magnet link couldn't be read) | 500 | `errorCode: "INVALID_TORRENT"`, `retryable: false` |

Every error answer still has its text in `error`, as before; the status stays 500, as before, so
clients that only read `error` keep working (they show it in their error message). The new
fields follow the structured error contract of #14 (`errorCode`, `retryable`, `details`); they are
written only when there is a code (`internal/shared/httpx`: an error implementing `Coded`, such as
`FilePreviewsError`, or a `CodedError`). Unlike the older codes
(`LANES_FULL: …`), these new ones have no `CODE: ` prefix in `error`: no client parses them from
the text, and the text is shown to the user as it is.

### When is it "not available yet"?

`FILE_LIST_PENDING` means the release itself isn't ready, never that the service failed:

- **Debrid (TorBox):** the swarm lookup (`torrentinfo`) ran out of time, TorBox answered that it
  couldn't read the metadata (HTTP 200 with `"success": false`), or it found the torrent without
  files. An HTTP error (5xx, 404…), a refused connection or a rate limit is `DEBRID_ERROR` with
  `retryable: true`; an invalid API key (401, 403, on the cache check or the lookup) is
  `DEBRID_ERROR` with `retryable: false`. The stream start reads the same signal: during an
  outage it fails with the service's error instead of adding the release and waiting for files
  that won't come.
- **Torrent streaming:** the peers didn't send the metadata within **30 s**. The file chooser
  waits less than the TV app's request timeout (45 s), so the TV gets this answer instead of a
  timeout of its own; a stream start still waits up to a minute. The file chooser and a start
  on the same release share one torrent: whichever gives up first leaves it to the other, and
  the file chooser no longer drops the torrent when it has the list (a start may already use
  it). A torrent that only the file chooser loaded is dropped after 3 minutes unused, or when the
  next torrent is added; the cleanup on adding a torrent never drops one that someone still waits
  for (a start of another release waiting for its metadata).

Example, a release the debrid service hasn't cached yet:

```json
{
  "error": "This release isn't cached at the debrid service yet, so its file list couldn't be read in time. Use auto-select or start it without picking a file: the episode's file is chosen once its files are known.",
  "errorCode": "FILE_LIST_PENDING",
  "retryable": true,
  "details": { "canStartWithoutFile": true }
}
```

## What a client does with each

- **`FILE_LIST_PENDING`** with `details.canStartWithoutFile: true` (debrid streaming): show the
  `error` text and offer to play anyway: auto-select, or the debrid start
  (`POST /api/v1/debrid/stream/start`) with this `torrent` and no `fileId`/`fileIndex`. The server
  adds the release and picks the episode's file once the service knows the files (see
  [Debrid stream start](../architecture/debrid-stream-start.md)).
- **`FILE_LIST_PENDING`** with `canStartWithoutFile: false` (torrent streaming, or a debrid
  service that can't list an added release): a start would wait for the same list. Offer to try
  again or to pick another release.
- **`[]`**: say the release has no video file.
- **`DEBRID_ERROR`, `TORRENT_ERROR`, `INVALID_TORRENT`**: show the `error` text; offer to try
  again only when `retryable` is true.

The TV app and the web interface both act on these codes (the TV in
`src/features/stream-start/domain/file-chooser-state.ts`, the web in
`seanime-web/src/app/(main)/_features/stream-start/file-chooser-state.ts`): the file chooser
shows the server's text under a short title ("This release isn't ready yet", "No video files",
"Couldn't list the files"), with "Play anyway" (the debrid start without a file) and
"Auto-select" when `canStartWithoutFile` is true, and Retry only when `retryable` isn't false.
The web no longer shows an error toast for these routes: the chooser says it, worded like the
web's toasts (a profile or viewing slot code such as `PROFILE_REQUIRED` or `LANES_FULL` in plain
words, never a raw code).

## The web's stream start messages

Besides the file chooser, the web shows the same plain messages as the TV while an episode
starts (`seanime-web/src/app/(main)/_features/stream-start/`):

- **Steps** (`stream-start-steps.ts`): the floating stream pill and the player's loading screen
  say "Searching for a release...", "Adding the release...", "Downloading... 45%",
  "Preparing..." and "Starting playback..." instead of the server's technical texts ("Analyzing
  selected torrent...", "Awaiting stream: 45%", auto-select's "Querying <extension> for Episode
  3..."). A text that isn't a known step (the language wait) is shown as the server wrote it,
  without a debrid service's name, a link or a token.
- **Episode not found** (`episode-not-found.ts`, `episode-not-found-card.tsx`): when a start
  fails because no release of the episode exists (auto-select's "no torrents found"), or the
  release search for the episode to stream comes back empty (no typed query, no resolution
  filter; only once the debounced search ran with what the viewer typed, once per search and
  again after Try again, not on an airing show's automatic retries), a card says "Sorry, we couldn't find this episode" with OK and Try again (the same
  start, or the same search, again), instead of an error toast with the server's text. Only
  reports meant for this tab open it: the start request's own HTTP error (a prepared next
  episode isn't registered and never opens it) and the browser player's `abort-open`, which the
  server sends only to the starting client. The `debrid-stream-state` failure event goes to
  every client (it has no client id), so it never opens the card; it only keeps the error toast
  away while this tab's start is in flight or its card shows. A start can open the card only
  until its answer (success or error; also disarmed from the hook's own `onSettled`, which runs
  when the component unmounted), so a start that failed another way (viewing slots full,
  network error) can't be revived by another viewer's failure. The tests run the real React
  Query callback order (`start-request-sequence.test.ts`).

## Where it is

- The reasons: `internal/modules/playback/contracts/file_previews.go` (`FilePreviewsError`).
- Debrid: `internal/modules/playback/application/debridstream/previews.go` and
  `previews_error.go`; what TorBox's answers mean: `swarmUnavailable` in
  `internal/modules/debrid/infrastructure/torbox/file_list.go`; torrent streaming: `internal/torrentstream/previews.go` and
  `previews_error.go`.
- The HTTP answer: the routes in `internal/modules/debrid/webapi/debrid.go` and
  `internal/modules/playback/webapi/torrentstream.go`; `FilePreviewsError` implements `httpx.Coded`;
  the fields of an error answer: `internal/shared/httpx/coded_error.go`, `response.go`.
- The web: `seanime-web/src/app/(main)/_features/stream-start/` (tests next to each file:
  `file-chooser-state.test.ts`, `stream-start-steps.test.ts`, `episode-not-found.test.ts`,
  `start-request-sequence.test.ts`),
  used by the file choosers in `seanime-web/src/app/(main)/entry/_containers/` and the stream
  pill (`torrent-stream/playback-play-pill.tsx`).
- Tests: `previews_error_test.go` in both packages,
  `internal/modules/debrid/infrastructure/torbox/file_list_errors_test.go` (503, 401/403, refused
  connection, no metadata, timeout, through the adapter),
  `internal/modules/playback/contracts/file_previews_test.go` (the JSON answers),
  `internal/torrentstream/shared_torrent_test.go` (shared torrents, idle cleanup),
  `internal/shared/httpx/coded_error_test.go`.
