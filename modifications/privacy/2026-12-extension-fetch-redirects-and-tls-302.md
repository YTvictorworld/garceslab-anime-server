# Extension requests can't be redirected outside their allowed domains, and check TLS certificates (#302)

Date: 2026-12
Files: `internal/modules/extensions/application/gojabindings/fetch.go`, `internal/modules/extensions/application/gojabindings/fetch_redirect_guard.go`, `internal/modules/extensions/application/extensionrepo/goja_plugin_types/core.d.ts`, `internal/modules/extensions/application/extensionrepo/goja_plugin_types/plugin.d.ts`, `internal/security/outbound.go`, `docs/features/extension-network-access.md`, `.github/scripts/known-failing-go-tests.txt`

## 2026-12 (fetch redirects and TLS certificates, #302)

- **Redirects** (`fetch_redirect_guard.go`): Seanime checked an extension's allowed domains
  only on the first URL of a `fetch`; the redirects after it were followed unchecked, so a site
  on an allowed domain could send the extension (and what it sends, such as tokens in headers)
  to any other site, or to the server's own machine and local network. Now, before each followed
  redirect is sent, its URL goes through the same checks as the first URL (allowed domains,
  strict mode) and only `http` and `https` are followed. When the hop connects, the address the
  socket really connects to (a dialer `Control`, after DNS, on both clients: the Chrome TLS
  handshake runs on that connection) may be private or local only if a rule names the hop's
  host itself (`*` and `*.example.com` don't count), or if the redirect was sent by the host the
  extension asked for over a connection that really went to a private address. A first version
  of this PR checked names instead; the review showed a name with a public and a private
  address, DNS rebinding and the same name on another port got around it, and that a private
  host reached through a redirect could chain the extension to another private address; a
  re-review showed a hop back to a private host:port reused the earlier connection without a
  new check, so `checkRedirect` now refuses a hop to a host:port the chain already reached on a
  private address under the same rule. Hops
  carried by a proxy (`HTTP_PROXY`) aren't address-checked: the proxy connects. Still at most 10
  redirects; `redirect: "manual"` and `"error"` are unchanged; the first URL keeps its rules.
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
- `internal/security`: `IsPrivateNetworkAddr` is exported (unchanged: strict mode's rule), and
  `IsRedirectSensitiveAddr`, used only by the redirect check, adds 100.64.0.0/10 (carrier-grade
  NAT, Tailscale) and NAT64 addresses (`64:ff9b::/96`, judged by the IPv4 address they carry).
  Strict mode is unchanged for those ranges: extending it (it would block Tailscale peers for the
  media and image proxies, subtitles by URL, the marketplace and extension fetch) is an open
  owner decision.
- Plugin types (`core.d.ts`, `plugin.d.ts`): `url` is documented as the last URL after
  redirects.
- Tests (each fails before the change): `gojabindings/fetch_redirect_tls_test.go`
  (`TestFetchRedirectToNotAllowedHostIsBlocked`, `TestFetchRedirectToNonHTTPSchemeIsBlocked`,
  `TestFetchRedirectWithinAllowedHostsWorks`, `TestFetchRejectsBadCertificate`,
  `TestFetchAcceptsTrustedCertificate`), `gojabindings/fetch_redirect_private_test.go`
  (`TestFetchRedirectPrivateAddressRules`, `TestFetchRedirectFromNameWithPublicAndPrivateAddress`,
  `TestFetchRedirectDNSRebinding`, `TestFetchRedirectSameHostOtherPort`,
  `TestFetchRedirectPrivateChaining`, `TestFetchRedirectPrivateChainingRealDialer`,
  `TestFetchRedirectBackToReusedPrivateConnection`;
  `TestFetchRedirectGuardThroughProxy`), `fetch_test.go` (`TestFetchRedirectOptions`) and
  `internal/security/outbound_test.go` (`TestPrivateAndRedirectSensitiveAddrs`,
  `TestValidateOutboundURLStrictLeavesCGNATAndNAT64`). See
  [What extensions may reach on the network](../../docs/features/extension-network-access.md).
