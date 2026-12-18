# The debrid stream start walks an explicit state machine (#266)

Date: 2026-12
Files: `internal/modules/playback/domain/`, `internal/modules/playback/application/debridstream/`, `internal/handlers/playback_start_flow_characterization_test.go`, `internal/handlers/playback_routes_characterization_test.go`, `docs/development/testing.md`, `AGENTS.md`

## 2026-12 (refactor step S-15 (e), #266)

Nothing changes for people using the TV or the web.

- **The start as a state machine** (`internal/modules/playback/domain/startstream.go`, new): the
  debrid stream start (Seanime's `debrid/client` start, with Garceslab Anime's slots, language
  wait and file list read after adding) now records its steps in the states of plan §4.6 bis
  (selecting, adding, downloading in the debrid service, choosing the file, waiting for the link,
  ready, and stalled, cancelled, failed), each with a reason, through
  `application/debridstream/start_run.go`. The events, slots, viewer sessions and the relayed
  lane work as before; tests in `domain/startstream_test.go` (every pair of states) and
  `application/debridstream/start_run_test.go` (the states of every path of the start).
- **The waits as a policy** (`domain/startpolicy.go`, new): the pause after adding a release, the
  file-list poll, limit and read failures, and the language wait's limit and stall, with the same
  values as before; the language wait's "gave up" decision is a pure function
  (`domain/startpolicy_test.go`, `application/debridstream/start_policy_test.go`).
- **Separate ports** (`application/debridstream/ports.go`, `start_ports.go`): reading an added
  torrent's file list, choosing the episode's file and asking for the link go through
  `TorrentMetadata`, `FilePicker` and `StreamLinkProvider`, adapted to the debrid provider; same
  calls and errors (`start_ports_test.go`).
- **Characterization tests recorded first** (`application/debridstream/start_flow_characterization_test.go`,
  `internal/handlers/playback_start_flow_characterization_test.go`); the playback routes golden
  no longer depends on which tests ran before it. See `../../docs/development/testing.md` and
  `internal/modules/playback/README.md`.
