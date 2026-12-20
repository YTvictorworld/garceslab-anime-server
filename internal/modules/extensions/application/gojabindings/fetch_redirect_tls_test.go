package goja_bindings

import (
	"context"
	"crypto/x509"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gojautil "seanime/internal/util/goja"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#302): fetch checked the allowed domains only on the first URL, so a server
// on an allowed domain could redirect the extension anywhere; and the client used for the
// Cloudflare bypass did not check TLS certificates.

// fetchOutcome is what a test needs from one settled fetch promise.
type fetchOutcome struct {
	state      goja.PromiseState
	err        string
	status     int64
	url        string
	redirected bool
	body       string
}

// runFetch runs one fetch call (js, a JS expression) on a runtime whose fetch allows
// allowedDomains, and waits for its promise.
func runFetch(t *testing.T, allowedDomains []string, rootCAs *x509.CertPool, js string) fetchOutcome {
	t.Helper()
	vm := goja.New()
	f := BindFetch("", vm, allowedDomains)
	f.rootCAs = rootCAs
	defer f.Close()

	lock := gojautil.RuntimeLock(vm)
	lock.Lock()
	val, err := vm.RunString(js)
	var promise *goja.Promise
	if err == nil {
		promise, _ = val.Export().(*goja.Promise)
	}
	lock.Unlock()
	require.NoError(t, err)
	require.NotNil(t, promise, "fetch should return a promise")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, gojautil.WaitForPromiseLocked(ctx, lock, promise))

	lock.Lock()
	defer lock.Unlock()
	out := fetchOutcome{state: promise.State()}
	if out.state == goja.PromiseStateRejected {
		out.err = promise.Result().String()
		return out
	}
	obj := promise.Result().ToObject(vm)
	out.status = obj.Get("status").ToInteger()
	out.url = obj.Get("url").String()
	out.redirected = obj.Get("redirected").ToBoolean()
	if text, ok := goja.AssertFunction(obj.Get("text")); ok {
		v, err := text(obj)
		require.NoError(t, err)
		out.body = v.String()
	}
	return out
}

// bothClients runs fn once for the Cloudflare-bypass client and once for the plain client.
func bothClients(t *testing.T, fn func(t *testing.T, opts string)) {
	for _, c := range []struct{ name, opts string }{
		{"bypass", "{}"},
		{"plain", "{ noCloudflareBypass: true }"},
	} {
		t.Run(c.name, func(t *testing.T) { fn(t, c.opts) })
	}
}

// redirectServer answers /to?u=<url> with a redirect to <url> and counts the requests to /secret.
func redirectServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var secretHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/to":
			http.Redirect(w, r, r.URL.Query().Get("u"), http.StatusFound)
		case "/secret":
			secretHits.Add(1)
			_, _ = w.Write([]byte("secret"))
		case "/ok":
			_, _ = w.Write([]byte("ok"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server, &secretHits
}

// localhostURL is server's URL with the host written as "localhost": the same server, but a host
// the allowed-domain rules treat as a different one than 127.0.0.1.
func localhostURL(t *testing.T, server *httptest.Server) string {
	t.Helper()
	u, err := url.Parse(server.URL)
	require.NoError(t, err)
	return "http://localhost:" + u.Port()
}

func redirectJS(server *httptest.Server, target, opts string) string {
	return fmt.Sprintf(`fetch(%q + "/to?u=" + encodeURIComponent(%q), %s)`, server.URL, target, opts)
}

func TestFetchRedirectToNotAllowedHostIsBlocked(t *testing.T) {
	bothClients(t, func(t *testing.T, opts string) {
		server, secretHits := redirectServer(t)
		target := localhostURL(t, server) + "/secret"

		out := runFetch(t, []string{"127.0.0.1"}, nil, redirectJS(server, target, opts))

		require.Equal(t, goja.PromiseStateRejected, out.state, "the redirect to a host that isn't allowed must fail the fetch")
		require.Contains(t, out.err, "network access denied")
		require.Contains(t, out.err, "redirect to '"+target+"'")
		require.Contains(t, out.err, "does not match any allowed domain patterns")
		require.Zero(t, secretHits.Load(), "the not-allowed host must not be reached")
	})
}

func TestFetchRedirectToNonHTTPSchemeIsBlocked(t *testing.T) {
	for _, target := range []string{"file:///etc/passwd", "data:text/plain,hello", "ftp://example.com/x"} {
		t.Run(strings.SplitN(target, ":", 2)[0], func(t *testing.T) {
			bothClients(t, func(t *testing.T, opts string) {
				server, _ := redirectServer(t)
				out := runFetch(t, []string{"*"}, nil, redirectJS(server, target, opts))
				require.Equal(t, goja.PromiseStateRejected, out.state)
				require.Contains(t, out.err, "network access denied")
				require.Contains(t, out.err, "only http and https")
			})
		})
	}
}

func TestFetchRedirectWithinAllowedHostsWorks(t *testing.T) {
	bothClients(t, func(t *testing.T, opts string) {
		server, secretHits := redirectServer(t)

		// To another allowed host.
		target := localhostURL(t, server) + "/secret"
		out := runFetch(t, []string{"127.0.0.1", "localhost"}, nil, redirectJS(server, target, opts))
		require.Equal(t, goja.PromiseStateFulfilled, out.state, out.err)
		require.Equal(t, int64(http.StatusOK), out.status)
		require.Equal(t, target, out.url)
		require.True(t, out.redirected)
		require.Equal(t, "secret", out.body)
		require.Equal(t, int32(1), secretHits.Load())

		// Within the same allowed host.
		out = runFetch(t, []string{"127.0.0.1"}, nil, redirectJS(server, "/ok", opts))
		require.Equal(t, goja.PromiseStateFulfilled, out.state, out.err)
		require.Equal(t, server.URL+"/ok", out.url)
		require.True(t, out.redirected)
		require.Equal(t, "ok", out.body)

		// With every domain allowed (the default), from a private address to another one: the
		// extension could reach either directly.
		out = runFetch(t, []string{"*"}, nil, redirectJS(server, target, opts))
		require.Equal(t, goja.PromiseStateFulfilled, out.state, out.err)
		require.Equal(t, target, out.url)
	})
}

// A server whose certificate the client doesn't trust must be refused by both clients: one
// signed by an authority that isn't trusted, and a trusted one issued for another host.
func TestFetchRejectsBadCertificate(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("should not be read"))
	}))
	defer server.Close()
	trusted := x509.NewCertPool()
	trusted.AddCert(server.Certificate())
	u, err := url.Parse(server.URL)
	require.NoError(t, err)

	cases := []struct {
		name    string
		rootCAs *x509.CertPool
		url     string
	}{
		// The httptest certificate is self-signed: not trusted by the system authorities.
		{"untrusted authority", nil, server.URL},
		// Trusted, but issued for 127.0.0.1, ::1 and example.com, not localhost.
		{"wrong host", trusted, "https://localhost:" + u.Port()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			bothClients(t, func(t *testing.T, opts string) {
				out := runFetch(t, []string{"*"}, c.rootCAs, fmt.Sprintf(`fetch(%q, %s)`, c.url+"/x", opts))
				require.Equal(t, goja.PromiseStateRejected, out.state, "a bad certificate must fail the fetch")
				require.Contains(t, out.err, "certificate")
			})
		})
	}
	require.Zero(t, hits.Load(), "no request may reach a server with a bad certificate")
}

// With the certificate trusted, both clients reach the server, over HTTP/1.1 and HTTP/2: the
// Chrome TLS fingerprint of the bypass client does not need certificate checks turned off.
func TestFetchAcceptsTrustedCertificate(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		t.Run(fmt.Sprintf("http2=%v", h2), func(t *testing.T) {
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = fmt.Fprintf(w, "proto=%d", r.ProtoMajor)
			}))
			server.EnableHTTP2 = h2
			server.StartTLS()
			defer server.Close()
			trusted := x509.NewCertPool()
			trusted.AddCert(server.Certificate())

			bothClients(t, func(t *testing.T, opts string) {
				out := runFetch(t, []string{"*"}, trusted, fmt.Sprintf(`fetch(%q, %s)`, server.URL+"/x", opts))
				require.Equal(t, goja.PromiseStateFulfilled, out.state, out.err)
				require.Equal(t, int64(http.StatusOK), out.status)
				if h2 {
					require.Equal(t, "proto=2", out.body)
				} else {
					require.Equal(t, "proto=1", out.body)
				}
			})
		})
	}
}

// The private-address rule of redirects, with DNS faked: a site on a public address may not send
// the extension to a private or loopback one, unless an allowed-domain rule names that host.
func TestFetchRedirectFromPublicToPrivateAddress(t *testing.T) {
	fakeDNS := map[string][]netip.Addr{
		"cdn.example.com":    {netip.MustParseAddr("93.184.216.34")},
		"other.example.org":  {netip.MustParseAddr("93.184.216.35")},
		"rebind.example.com": {netip.MustParseAddr("10.0.0.7")},
		"nas.lan":            {netip.MustParseAddr("192.168.1.20")},
		"tv.lan":             {netip.MustParseAddr("192.168.1.30")},
	}
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		if addrs, ok := fakeDNS[host]; ok {
			return addrs, nil
		}
		return nil, fmt.Errorf("no such host %q", host)
	}

	cases := []struct {
		name    string
		allowed []string
		from    string // the URL the extension asked for
		via     string // a hop between from and to, if any
		to      string
		denied  string // "" = allowed
	}{
		{"public to public", []string{"*"}, "https://cdn.example.com/a", "", "https://other.example.org/b", ""},
		{"public to loopback IP", []string{"*"}, "https://cdn.example.com/a", "", "http://127.0.0.1:8080/admin", "private or local address"},
		{"public to localhost", []string{"*"}, "https://cdn.example.com/a", "", "http://localhost:43211/api", "private or local address"},
		{"public to LAN IP", []string{"*"}, "https://cdn.example.com/a", "", "http://192.168.1.1/", "private or local address"},
		{"public to IPv6 loopback", []string{"*"}, "https://cdn.example.com/a", "", "http://[::1]:8080/", "private or local address"},
		{"public to name resolving to private", []string{"*"}, "https://cdn.example.com/a", "", "http://rebind.example.com/", "private or local address"},
		{"public to name that doesn't resolve", []string{"*"}, "https://cdn.example.com/a", "", "http://nowhere.invalid/", "private or local address"},
		{"public to private named in the allowed domains", []string{"cdn.example.com", "http://192.168.1.1"}, "https://cdn.example.com/a", "", "http://192.168.1.1/", ""},
		{"public to private matched by a subdomain rule", []string{"*.example.com"}, "https://cdn.example.com/a", "", "http://rebind.example.com/", ""},
		{"private to private", []string{"*"}, "http://nas.lan:3000/a", "", "http://tv.lan:8080/b", ""},
		{"private IP to loopback", []string{"*"}, "http://192.168.1.20/a", "", "http://127.0.0.1:8080/b", ""},
		{"same host", []string{"*"}, "http://localhost:3000/a", "", "http://localhost:3000/b", ""},
		{"private, public, then private", []string{"*"}, "http://nas.lan:3000/a", "https://cdn.example.com/b", "http://tv.lan:8080/c", "redirect from 'cdn.example.com'"},
		{"public, public, back to the private host asked for", []string{"*"}, "http://localhost:3000/a", "https://cdn.example.com/b", "http://localhost:3000/c", ""},
		{"not in the allowed domains", []string{"cdn.example.com"}, "https://cdn.example.com/a", "", "https://other.example.org/b", "does not match any allowed domain patterns"},
		{"file scheme", []string{"*"}, "https://cdn.example.com/a", "", "file:///etc/passwd", "only http and https"},
		{"data scheme", []string{"*"}, "https://cdn.example.com/a", "", "data:text/plain,hi", "only http and https"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := NewFetch("", goja.New(), c.allowed)
			f.lookupIP = lookup
			from, err := http.NewRequest(http.MethodGet, c.from, nil)
			require.NoError(t, err)
			to, err := http.NewRequest(http.MethodGet, c.to, nil)
			require.NoError(t, err)

			via := []*http.Request{from}
			if c.via != "" {
				hop, err := http.NewRequest(http.MethodGet, c.via, nil)
				require.NoError(t, err)
				via = append(via, hop)
			}
			err = f.checkRedirect(to, via)
			if c.denied == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), "network access denied")
			require.Contains(t, err.Error(), c.denied)
		})
	}
}
