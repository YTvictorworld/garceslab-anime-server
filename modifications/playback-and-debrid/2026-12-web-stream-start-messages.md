# The web explains why a release isn't ready and shows simple loading steps

Date: 2026-12
Files: `seanime-web/src/app/(main)/_features/stream-start/`, `seanime-web/src/app/(main)/entry/_containers/debrid-stream/debrid-stream-file-selection-modal.tsx`, `seanime-web/src/app/(main)/entry/_containers/torrent-stream/torrent-stream-file-selection-modal.tsx`, `seanime-web/src/app/(main)/entry/_containers/torrent-stream/playback-play-pill.tsx`, `seanime-web/src/app/(main)/entry/_containers/debrid-stream/_lib/handle-debrid-stream.ts`, `seanime-web/src/app/(main)/entry/_containers/torrent-stream/_lib/handle-torrent-stream.ts`, `seanime-web/src/app/(main)/_features/native-player/native-player.tsx`, `seanime-web/src/app/(main)/_features/layout/main-layout.tsx`, `seanime-web/src/app/(main)/entry/_containers/torrent-search/torrent-search-container.tsx`, `seanime-web/src/api/client/requests.ts`, `seanime-web/src/api/hooks/debrid.hooks.ts`, `seanime-web/src/api/hooks/torrentstream.hooks.ts`, `seanime-web/src/lib/server/server-error-messages.ts`, `docs/features/file-chooser-errors.md`

## 2026-12 (web: the TV's stream start and file chooser messages)

- **File chooser** (`_features/stream-start/file-chooser-state.ts`, `file-chooser-problem.tsx`,
  the debrid and torrent streaming file selection drawers): Seanime showed an empty list and a
  disabled Stream button when the release's files couldn't be listed, with the server's raw text
  in a toast. The web now reads the server's `errorCode` (#151): "This release isn't ready yet"
  with the server's text, "Play anyway" (the debrid start without a file) and "Auto-select" when
  `details.canStartWithoutFile` is true; "No video files" for an empty list; Retry only when the
  server says another try can work. The file list routes no longer toast.
- **Plain steps** (`stream-start-steps.ts`, the stream pill, the player's loading screen):
  "Searching for a release...", "Adding the release...", "Downloading... 45%", "Preparing...",
  "Starting playback..." instead of "Analyzing selected torrent...", "Awaiting stream: 45%",
  `Adding torrent "<name>"` or auto-select's "Querying <extension> for Episode 3...", the same
  steps as the TV app. Other texts are shown without a debrid service's name, link or token.
- **Episode not found card** (`episode-not-found.ts`, `episode-not-found-card.tsx`): a start that
  fails because no release of the episode exists, or an empty release search for the episode to
  stream, opens "Sorry, we couldn't find this episode" with OK and Try again (the same start or
  search), instead of an error toast. Only reports meant for this tab open it (the start's own
  HTTP error, the player's abort-open); the debrid stream state event goes to every client and
  only keeps the toast away. A start can open it only until its answer. `useServerMutation` takes
  `quietError` (with the request's variables) for this.
- The web's service name filter (`scrubSensitiveText`) also covers Offcloud and Premiumize.me.
- See `docs/features/file-chooser-errors.md`; tests in `file-chooser-state.test.ts`,
  `stream-start-steps.test.ts`, `episode-not-found.test.ts`, `start-request-sequence.test.ts` and
  `lib/server/server-error-messages.test.ts`.
