# The server's logs never name the debrid service (#376)

Date: 2026-12
Files: `internal/host/routes.go`, `internal/modules/releases/application/trackprobe/reader.go`, `internal/shared/logging/redact_service.go`, `internal/shared/logging/redact_error.go`, `internal/modules/debrid/webapi/debrid.go`, `internal/modules/playback/application/debridstream/`, `internal/modules/playback/infrastructure/directstream/stream.go`, `internal/modules/playback/infrastructure/directstream/httpstream.go`, `internal/modules/debrid/contracts/debrid.go`, `internal/modules/debrid/infrastructure/`, `internal/modules/releases/application/autoselect/track_select.go`, `internal/modules/playback/application/debridstream/language_wait.go`, `internal/modules/playback/application/debridstream/repository.go`, `docs/architecture/debrid-stream-start.md`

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
- **Nor through its links and hosts** (review of #376): `RedactURL` keeps scheme and host, and a
  debrid link's host names the service (`api.real-debrid.com`, its CDN), also in Go's network
  errors (`dial tcp: lookup api.real-debrid.com: no such host`). New `logging.RedactServiceURL`,
  `RedactServiceText`, `RedactServiceError` and `RedactServiceErrorOf` turn every link into
  `debrid://…` and the hosts into `debrid-host`; the adapters (every logged error, the requests'
  errors, AllDebrid's "URL: …/magnet/upload" line), Seanime's debrid routes, the debrid download
  and the direct stream reader use them, and the remaining JSON decode errors become
  `ErrUnexpectedAnswer`. Tests in `logging/redact_service_test.go` and each adapter's
  `service_host_test.go` (the requests go to the service's real host and fail at its lookup).
- **The request log hides the address's secrets, and IP addresses are hidden too** (test-server
  run; `internal/host/routes.go`, `logging/redact_service.go`, `trackprobe/reader.go`): the
  request log (lecho's fields) printed a font's link with the stream's whole `?token=`; it now
  writes the same fields itself with the address and the referer through `RedactText`. The
  service redaction also hides IP addresses other than loopback (a CDN's, "dial tcp <ip>:443"),
  and the track probe's errors go through it. Tests in `internal/host/request_log_test.go` and
  `logging/redact_service_test.go`.
- **A failed torrent of a batch is shown to the device that asked, redacted** (review of #376;
  `internal/modules/debrid/webapi/debrid.go`): Seanime broadcast its raw error as a toast to every
  client; it now goes to the requester only, through `RedactServiceError`. Test in
  `debrid/webapi/toast_test.go`.
