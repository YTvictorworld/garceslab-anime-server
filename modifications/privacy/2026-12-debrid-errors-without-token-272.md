# Debrid errors never show the service's link or API key (#272)

Date: 2026-12
Files: `internal/shared/logging/redact_error.go`, `internal/modules/debrid/infrastructure/torbox`, `internal/modules/debrid/infrastructure/realdebrid/realdebrid.go`, `internal/modules/debrid/infrastructure/alldebrid/alldebrid.go`, `internal/modules/debrid/infrastructure/premiumize/premiumize.go`, `internal/modules/playback/application/debridstream`, `internal/handlers/debrid.go`, `internal/plugin/debrid.go`, `internal/core/modules.go`, `docs/architecture/debrid-stream-start.md`

## 2026-12 (debrid errors without the service's key, #272)

- **The leak**: Go's HTTP client and `url.Parse` put the whole URL in their errors. TorBox's
  `requestdl?token=…` URL and its download links carry the user's API key, and AllDebrid's
  delete call sends `apikey=…` in the query. When getting the stream link failed, that text
  reached the "Failed to get stream URL, …" status sent to the client, the log, and (since
  #267) the HTTP 500 answer of an awaited start and a plugin's rejected promise. The debrid
  routes (torrent list, local download, delete…) and the plugin debrid API answered such errors
  as they were, and the local download logged the download link and named the file after its
  query.
- **Redaction helper** (`internal/shared/logging/redact_error.go`): `RedactError` and
  `RedactText` reduce every URL in an error text to its scheme and host (`RedactURL`), hide
  token-like parameters (`token=`, `apikey=`, …) and bearer tokens, and drop the `*url.Error`
  from the chain (its cause stays, so `errors.Is(err, context.Canceled)` still works).
- **At the providers** (TorBox, Real-Debrid, AllDebrid, Premiumize): every request error is
  redacted where it is created. TorBox's `normalizeDownloadUrl` answers "the service sent a
  download link that isn't a valid URL" instead of `url.Parse`'s error, and the body of an
  undecodable TorBox answer is redacted before it is logged.
- **Defence in depth**: the stream start (`start_stream.go`, `start_run.go`,
  `language_wait.go`) redacts again before its statuses, its step reasons (an awaited start's
  answer), its returned error and its logs; the debrid routes (`internal/handlers/debrid.go`)
  and the plugin debrid API (`internal/plugin/debrid.go`) redact what they answer and log. The
  local download (`download.go`) logs its link through `RedactURL`, redacts its toasts and
  takes the file name from the link's path only.
- **Tests** (a fake service fails with a URL holding `token=SECRET123`; each test fails without
  the fix): `TestFailedDownloadLinkNeverShowsTheToken`, `TestStreamLinkRetriesNeverLogTheToken`
  (`torbox/token_leak_test.go`), `TestFailedRequestsNeverShowTheKey` /
  `TestFailedRequestsNeverShowTheToken` (`alldebrid`, `realdebrid`, `premiumize`),
  `TestFailedLinkNeverShowsTheProviderToken`, `TestFailedAddNeverShowsTheProviderToken`,
  `TestLocalDownloadNeverShowsTheToken` (`debridstream/provider_token_leak_test.go`: the answer,
  the recorded events, the step reasons and the log), `TestDebridRoutesNeverShowTheProviderToken`
  (`internal/handlers`: the HTTP answers, the events and the log),
  `TestDebridPromisesNeverShowTheProviderToken` (`internal/plugin`), and the helper's tests in
  `redact_error_test.go`.
- **From the review of #270**: `TestPanicInTheLinkStepAnswersAnAwaitedStartWithAFailure`
  (`start_await_panic_test.go`) pins the order of the link step's defers: a panic in the link
  step answers an awaited start with an error and ends in `failed`. A panic sends no
  `DirectStreamFailed` (only the start-failed hook runs); the test fails if `defer ready()` is
  no longer registered first. See
  [the debrid stream start](../../docs/architecture/debrid-stream-start.md#the-debrid-services-key-stays-out-of-errors-272).
