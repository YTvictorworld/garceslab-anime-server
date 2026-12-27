# The server's logs never name the debrid service (#376)

Date: 2026-12
Files: `internal/modules/debrid/contracts/debrid.go`, `internal/modules/debrid/infrastructure/`, `internal/modules/releases/application/autoselect/track_select.go`, `internal/modules/playback/application/debridstream/language_wait.go`, `internal/modules/playback/application/debridstream/repository.go`, `docs/architecture/debrid-stream-start.md`

## 2026-12 (logs without the debrid service's name, #376)

- **Log lines and errors say "debrid", not the service** (Seanime's debrid adapters under
  `internal/modules/debrid/infrastructure/`): their messages and errors started with
  `torbox:`, `realdebrid:`, `alldebrid:` or `premiumize:`, shown as `torbox > Download link
  retrieved` in `docker compose logs`; they now start with `debrid:`. An answer that can't be
  decoded is `debrid.ErrUnexpectedAnswer` instead of Go's JSON error, which names the type it
  decodes into (`torbox.Torrent`). The auto-select's and the language wait's log lines say "the
  debrid service" instead of "TorBox"/"Real-Debrid", and "No provider set" no longer prints the
  setting. Found on the test-server run of #100. See `docs/architecture/debrid-stream-start.md`;
  test `TestLogNeverNamesTheService` in `torbox/token_leak_test.go`, updated expectations in the
  adapters', the auto-select's and the language wait's tests.
