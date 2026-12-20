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

In strict mode (the server's secure mode set to `strict`) no request may reach a private or local address,
whatever the allowed domains say.

## Redirects

With `redirect: "follow"` (the default) fetch follows up to 10 redirects, and **every hop is
checked like the first URL** (since #302; before, only the first URL was checked and a site
could redirect the extension anywhere):

- the new URL must match the allowed domains, or the fetch fails with
  `network access denied: redirect to '…' does not match any allowed domain patterns`;
- only `http` and `https`: a redirect to `file:`, `data:`, `ftp:`… fails;
- a site on a public address may not send the extension to a private or local one
  (`127.0.0.1`, `localhost`, `192.168.x.x`, `10.x.x.x`, a name that resolves to one) unless an
  allowed-domain pattern names that host; `*` doesn't count. An extension allowed everywhere can
  still fetch a local address directly, and a redirect within the same host, or from a private
  address the extension reached directly to another one, is not limited.

`redirect: "manual"` returns the redirect itself (status 3xx), `redirect: "error"` fails on the
first redirect. After a followed redirect, the response's `url` is the last URL and
`redirected` is true.

## TLS certificates

Both clients fetch uses check the server's certificate: the default one, which looks like
Chrome to get past Cloudflare, and the plain one (`noCloudflareBypass: true`). A site with an
expired, self-signed or wrong-host certificate fails with a certificate error. Before #302 the
Chrome-like client skipped the check; the Chrome TLS fingerprint never needed that.

The tests are in
`internal/modules/extensions/application/gojabindings/fetch_redirect_tls_test.go` (redirects,
private addresses, certificates) and `fetch_test.go` (redirect modes, allowed-domain patterns).
