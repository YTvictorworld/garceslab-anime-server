# Download links, magnet passkeys and download file names stay private and contained (#278)

Date: 2026-12
Files: `internal/shared/logging/redact_error.go`, `internal/shared/logging/logging.go`, `internal/shared/logging/doc.go`, `internal/modules/playback/infrastructure/directstream/stream.go`, `internal/modules/playback/infrastructure/directstream/httpstream.go`, `internal/modules/playback/infrastructure/nativeplayer/events.go`, `internal/util/http/httprs.go`, `internal/modules/playback/application/debridstream/previews.go`, `internal/modules/playback/application/debridstream/finder.go`, `internal/modules/playback/application/debridstream/download.go`, `internal/torrentstream/previews.go`, `internal/modules/debrid/infrastructure/{torbox,realdebrid,premiumize,alldebrid}`, `docs/architecture/debrid-stream-start.md`

## 2026-12 (hardening from the review of #274, #278)

- **Download link token in stream logs and player errors** (`directstream/stream.go`,
  `directstream/httpstream.go`, `util/http/httprs.go`, `nativeplayer/events.go`): Seanime logged
  the debrid download link in full while it probed and opened a direct stream, the HTTP read
  seeker put it in every error it built, and an error from a stream that failed to load reached
  the TV as it was. TorBox's link carries the user's token. The link is now logged through
  `RedactURL`, the errors through `RedactError`, and the direct stream manager and the native
  player redact an error before it is shown. Tests: `TestDebridLinkTokenNeverReachesStreamLogsOrErrors`,
  `TestStreamLoadErrorSentToThePlayerNeverShowsTheToken` (`directstream/token_leak_test.go`),
  `TestReadSeekerErrorsNeverShowTheLinkToken` (`util/http/httprs_token_test.go`),
  `TestPlayerErrorNeverShowsALinkToken` (`nativeplayer/error_token_test.go`).
- **`RedactError` keeps the whole chain** (`redact_error.go`): since #272 it replaced the cause
  with the `*url.Error`'s own cause, so a sentinel wrapped next to the HTTP error
  (`fmt.Errorf("%w: %w", ErrX, urlErr)`) was lost. The redacted error now answers `errors.Is`
  and `errors.As` through the original error; only the text changes, and a `*url.Error` found
  through `errors.As` is a copy with its URL redacted. Test:
  `TestRedactErrorKeepsSentinelsAroundTheURLError`.
- **`RedactText` gaps and false positives** (`redact_error.go`): it now also hides `token%3D…`,
  JSON members (`"token":"…"`), `X-Api-Key:`/`api_key:` values, `Authorization: Basic …` and
  `Token …` credentials and JSON-escaped URLs, and no longer changes "the bearer of bad news",
  `sort key=title` or the bracket and punctuation after a URL or a `token=…` value. Test:
  `TestRedactTextCoversMoreSecretShapesAndLeavesPlainTextAlone`.
- **Magnet links and search plugin errors** (`logging.go`, `debridstream/previews.go`,
  `debridstream/finder.go`, `torrentstream/previews.go`, the four debrid services): the file
  previews and the services' "adding torrent" lines logged the whole magnet link, whose trackers
  carry a private tracker's passkey, and the manual selection logged the search plugin's error
  (its tracker's download URL) as it was. New `logging.RedactMagnet` keeps only the info hash;
  `RedactText` reduces magnet links the same way. Tests: `TestRedactMagnetKeepsOnlyTheInfoHash`,
  `TestFilePreviewsNeverLogTheMagnetPasskey`, `TestSearchPluginErrorNeverLogsThePasskey`
  (`debridstream/passkey_logs_test.go`), `TestAddTorrentNeverLogsTheMagnetPasskey` (TorBox,
  Real-Debrid, Premiumize, AllDebrid).
- **Download file names** (`debridstream/download.go`): the local download joined the name from
  the Content-Disposition header or the link's path to its temp folder as it was, so `../` (or
  `..%2F`, decoded afterwards) wrote the file outside it. `safeDownloadFilename` decodes the
  name, treats backslashes as separators, keeps only its last part and refuses an empty or dot
  name (the default name is kept). Test: `TestLocalDownloadFileNameCannotLeaveTheFolder`
  (`download_filename_test.go`). See
  [the debrid stream start](../../docs/architecture/debrid-stream-start.md#the-debrid-services-key-stays-out-of-errors-272).
