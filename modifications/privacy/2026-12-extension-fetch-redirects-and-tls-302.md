# Extension requests can't be redirected outside their allowed domains, and check TLS certificates (#302)

Date: 2026-12
Files: `internal/modules/extensions/application/gojabindings/fetch.go`, `internal/security/outbound.go`, `docs/features/extension-network-access.md`, `.github/scripts/known-failing-go-tests.txt`

## 2026-12 (fetch redirects and TLS certificates, #302)

- **Redirects** (`fetch.go` `checkRedirect`): Seanime checked an extension's allowed domains
  only on the first URL of a `fetch`; the redirects after it were followed unchecked, so a site
  on an allowed domain could send the extension (and what it sends, such as tokens in headers)
  to any other site, or to the server's own machine and local network. Every followed redirect
  now goes through the same checks as the first URL (allowed domains, strict mode), only `http`
  and `https` are followed, and a redirect from a public address to a private or loopback one
  (literal address, `localhost`, or a name resolving to one) is refused unless an
  allowed-domain pattern names that host (`*` doesn't count). A redirect within the same host,
  or from a private address the extension reached directly, is not limited. Still at most 10
  redirects; `redirect: "manual"` and `"error"` are unchanged.
- **TLS certificates** (`fetch.go` `newFetchClient`): the Chrome-like client used to get past
  Cloudflare (the default) turned certificate checks off (`EnableInsecureSkipVerify`). It now
  checks them, like the plain client. The Chrome TLS fingerprint (uTLS) never needed the check
  off: req passes the certificate authorities and host name to uTLS, which verifies the server
  (tested over HTTP/1.1 and HTTP/2 against a TLS server whose authority the test trusts).
- **`url` and `redirected`** (`fetch.go` `fetchResult.finalURL`): the response took its URL from
  req's own request, which keeps the first URL, so after a followed redirect `url` was still the
  first URL and `redirected` always false. They now come from the last request.
  `TestFetchRedirectOptions` (skipped in CI as failing upstream) passes and is off the
  known-failing list.
- `internal/security`: `IsPrivateNetworkAddr` is exported for the redirect check (same rule as
  strict mode).
- Tests (each fails before the change): `gojabindings/fetch_redirect_tls_test.go`
  (`TestFetchRedirectToNotAllowedHostIsBlocked`, `TestFetchRedirectToNonHTTPSchemeIsBlocked`,
  `TestFetchRedirectWithinAllowedHostsWorks`, `TestFetchRedirectFromPublicToPrivateAddress`,
  `TestFetchRejectsBadCertificate`, `TestFetchAcceptsTrustedCertificate`) and
  `fetch_test.go` (`TestFetchRedirectOptions`). See
  [What extensions may reach on the network](../../docs/features/extension-network-access.md).
