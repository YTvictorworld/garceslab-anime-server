# Provider links out of the logs (#79)

Date: 2026-12
Files: `internal/debrid/client/finder.go`, `internal/torrentstream/finder.go`, `internal/torrents/autoselect/file_selection.go`, `docs/architecture/debrid-stream-start.md`

## 2026-12 (provider links out of the logs, #79)

- **Logs name the release, not the provider's link** (`internal/debrid/client/finder.go`,
  `internal/torrentstream/finder.go`, `internal/torrents/autoselect/file_selection.go`): the
  "Analyzing torrent from <link>" debug line, the "Error scraping magnet link" and "Error adding
  torrent" lines, and the "could not get magnet link from <link>" error (also shown to the user)
  printed the release's provider link. For a streaming addon that is its playback URL, which can
  carry the user's private addon configuration. They now print the release's name. See
  `docs/architecture/debrid-stream-start.md`; tests in `client/provider_link_logs_test.go`,
  `torrentstream/provider_link_logs_test.go`, `autoselect/provider_link_logs_test.go`.
