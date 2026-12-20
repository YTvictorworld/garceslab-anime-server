# What extensions may reach on the network
<!-- summary: The allowed domains of an extension's fetch, how redirects are checked, private and local addresses, and TLS certificate checks -->

Extensions (stream sources such as AIOStreams, metadata and torrent providers) and plugins send
their network requests with `fetch`. The server sends them, so it decides what they may reach.

## Allowed domains

Content extensions (stream sources, metadata and torrent providers) may reach every domain
(`*`). A plugin may reach only the domains its manifest lists
(`permissions.networkAccess.allowedDomains`); with none, only the domains every extension may
reach (AniList, MyAnimeList, GitHub, Trakt, Kitsu, Simkl, Google fonts and APIs), which are added
to every list. A pattern can be a host (`example.com`), every
subdomain (`*.example.com`), a scheme (`https://example.com`), a port (`example.com:8443`) or a
path (`example.com/api/` for everything below `/api/`). `localhost` also matches `127.0.0.1` and
`::1`. A URL that matches no pattern fails with
`network access denied: URL '…' does not match any allowed domain patterns`.

In strict mode (the server's secure mode set to `strict`) fetch refuses a URL whose host is a
private or local address, or a name that resolves to one. That check looks at the name before
the request is sent; it is the same for every hop of a redirect.

For strict mode, "private or local" means: loopback (`127.0.0.0/8`, `::1`, `localhost`),
private networks (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7`), link-local
(`169.254.0.0/16`, cloud metadata included, `fe80::/10`), multicast and unspecified (`0.0.0.0`,
`::`). Carrier-grade NAT and Tailscale addresses (`100.64.0.0/10`) and NAT64 addresses are not
refused by strict mode.

## Redirects

With `redirect: "follow"` (the default) fetch follows up to 10 redirects (since #302; before,
only the first URL was checked and a site could redirect the extension anywhere).

Before each hop is sent, its URL is checked like the first one:

- it must match the allowed domains, or the fetch fails with
  `network access denied: redirect to '…' does not match any allowed domain patterns`;
- only `http` and `https`: a redirect to `file:`, `data:`, `ftp:`… fails;
- strict mode, as above.

When a hop connects, fetch checks **the address the connection really goes to**, after DNS. For
redirects, "private or local" is the strict-mode list above plus carrier-grade NAT and Tailscale
addresses (`100.64.0.0/10`) and NAT64 addresses (`64:ff9b::/96`) carrying one of those IPv4
addresses: no public site has a reason to send an extension into your tailnet. A redirect hop
may not connect to such an address unless:

- an allowed-domain pattern names that hop's host itself (`192.168.1.50`,
  `http://nas.lan:8080`); `*` and subdomain patterns (`*.example.com`) don't count; or
- the redirect was sent by the host the extension asked for, and fetch's connection to that host
  really went to a private or local address (a self-hosted service on your network redirecting
  to another device on it).

Otherwise the fetch fails with
`network access denied: redirect to '…' refused, it leads to the private or local address …`.
Because the check is on the connected address and not on names, a name with both a public and a
private address, a name whose DNS answer changes between lookups, or the same name on another
port can't get around it. A hop that goes back to a private host and port the request already
reached (which would reuse that connection without opening a new one) is held to the same rule
before it is sent. A private host reached through a redirect (even one named by a pattern) can't
send the extension on to another private address that no pattern names.

The first URL keeps its rules: an extension allowed everywhere (`*`) can still fetch a local
address directly. When the server sends its requests through a proxy (`HTTP_PROXY`,
`HTTPS_PROXY`), the proxy connects to the site, so this address check doesn't apply to the hops
it carries; the URL checks still do.

`redirect: "manual"` returns the redirect itself (status 3xx), `redirect: "error"` fails on the
first redirect. After a followed redirect, the response's `url` is the last URL and
`redirected` is true.

## TLS certificates

Both clients fetch uses check the server's certificate: the default one, which looks like
Chrome to get past Cloudflare, and the plain one (`noCloudflareBypass: true`). A site with an
expired, self-signed or wrong-host certificate fails with a certificate error. Before #302 the
Chrome-like client skipped the check; the Chrome TLS fingerprint never needed that.

The tests are in `internal/modules/extensions/application/gojabindings/`:
`fetch_redirect_tls_test.go` (redirect URL checks, certificates),
`fetch_redirect_private_test.go` (where a redirect may connect) and `fetch_test.go` (redirect
modes, allowed-domain patterns); the private addresses in `internal/security/outbound_test.go`.
