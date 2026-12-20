package goja_bindings

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#302): where a followed redirect may connect, checked end to end with made-up
// DNS. Every made-up address, public or private, is sent to the test's own servers on 127.0.0.1
// (same port), and the test records which made-up addresses fetch connected to.

// fakeNet is the made-up DNS and the record of the connections.
type fakeNet struct {
	mu sync.Mutex
	// dns answers a name; a name with several answers in answers gives them one per lookup, the
	// last one from then on (DNS rebinding).
	dns     map[string][]netip.Addr
	answers map[string][][]netip.Addr
	lookups map[string]int
	dialed  []netip.Addr
}

func newFakeNet() *fakeNet {
	return &fakeNet{dns: map[string][]netip.Addr{}, answers: map[string][][]netip.Addr{}, lookups: map[string]int{}}
}

func addrs(list ...string) []netip.Addr {
	out := make([]netip.Addr, 0, len(list))
	for _, a := range list {
		out = append(out, netip.MustParseAddr(a))
	}
	return out
}

func (n *fakeNet) lookup(_ context.Context, host string) ([]netip.Addr, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if seq, ok := n.answers[host]; ok {
		i := min(n.lookups[host], len(seq)-1)
		n.lookups[host]++
		return seq[i], nil
	}
	if a, ok := n.dns[host]; ok {
		return a, nil
	}
	return nil, fmt.Errorf("no such host %q", host)
}

func (n *fakeNet) dialAddr(ap netip.AddrPort) string {
	n.mu.Lock()
	n.dialed = append(n.dialed, ap.Addr())
	n.mu.Unlock()
	return fmt.Sprintf("127.0.0.1:%d", ap.Port())
}

func (n *fakeNet) dialedAddr(a string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, d := range n.dialed {
		if d == netip.MustParseAddr(a) {
			return true
		}
	}
	return false
}

func (n *fakeNet) setup(f *Fetch) {
	f.lookupIP = n.lookup
	f.dialAddr = n.dialAddr
}

// fakeRedirect asks fetch for first (http://<first>:<port>/to?u=<target>), whose answer redirects
// to target.
func fakeRedirect(port, first, target, opts string) string {
	return fmt.Sprintf(`fetch("http://%s:%s/to?u=" + encodeURIComponent(%q), %s)`, first, port, strings.ReplaceAll(target, "PORT", port), opts)
}

func requireRedirectRefused(t *testing.T, out fetchOutcome, n *fakeNet, never string) {
	t.Helper()
	require.Equal(t, goja.PromiseStateRejected, out.state, "the redirect must be refused")
	require.Contains(t, out.err, "network access denied")
	require.False(t, n.dialedAddr(never), "fetch must never connect to %s", never)
}

func serverPort(t *testing.T, url string) string {
	t.Helper()
	i := strings.LastIndex(url, ":")
	require.Positive(t, i)
	return url[i+1:]
}

func TestFetchRedirectPrivateAddressRules(t *testing.T) {
	cases := []struct {
		name    string
		allowed []string
		first   string // host the extension asks for
		target  string // where its answer redirects (PORT = the test server's port)
		// never is the address fetch must not connect to; "" = the redirect is followed.
		never string
	}{
		{"public to public", []string{"*"}, "pub.test", "http://pub2.test:PORT/secret", ""},
		{"public to loopback IP", []string{"*"}, "pub.test", "http://127.0.0.1:PORT/secret", "127.0.0.1"},
		{"public to localhost", []string{"*"}, "pub.test", "http://localhost:PORT/secret", "127.0.0.1"},
		{"public to IPv6 loopback", []string{"*"}, "pub.test", "http://[::1]:PORT/secret", "::1"},
		{"public to LAN IP", []string{"*"}, "pub.test", "http://192.168.1.1:PORT/secret", "192.168.1.1"},
		{"public to cloud metadata", []string{"*"}, "pub.test", "http://169.254.169.254:PORT/secret", "169.254.169.254"},
		{"public to CGNAT / Tailscale address", []string{"*"}, "pub.test", "http://100.100.100.100:PORT/secret", "100.100.100.100"},
		{"public to NAT64 of loopback", []string{"*"}, "pub.test", "http://[64:ff9b::7f00:1]:PORT/secret", "64:ff9b::7f00:1"},
		{"public to name resolving to private", []string{"*"}, "pub.test", "http://lan.test:PORT/secret", "10.0.0.7"},
		{"public to private named in the rules", []string{"pub.test", "http://192.168.1.1"}, "pub.test", "http://192.168.1.1:PORT/secret", ""},
		{"public to private matched only by a subdomain rule", []string{"*.example.com"}, "pub.example.com", "http://lan.example.com:PORT/secret", "10.0.0.7"},
		{"private to private", []string{"*"}, "nas.test", "http://192.168.1.30:PORT/secret", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server, secretHits := redirectServer(t)
			port := serverPort(t, server.URL)
			n := newFakeNet()
			n.dns["pub.test"] = addrs("203.0.113.10")
			n.dns["pub2.test"] = addrs("203.0.113.11")
			n.dns["pub.example.com"] = addrs("203.0.113.12")
			n.dns["lan.test"] = addrs("10.0.0.7")
			n.dns["lan.example.com"] = addrs("10.0.0.7")
			n.dns["localhost"] = addrs("127.0.0.1")
			n.dns["nas.test"] = addrs("192.168.1.20")

			out := runFetchWith(t, c.allowed, n.setup, fakeRedirect(port, c.first, c.target, "{}"))
			if c.never == "" {
				require.Equal(t, goja.PromiseStateFulfilled, out.state, out.err)
				require.Equal(t, "secret", out.body)
				return
			}
			requireRedirectRefused(t, out, n, c.never)
			require.Zero(t, secretHits.Load())
		})
	}
}

// The review of #305: a sender whose name has a public and a private address. The connection
// went to the public one (the attacker's server), but a check of the name saw the private one and
// let the redirect to a local address through.
func TestFetchRedirectFromNameWithPublicAndPrivateAddress(t *testing.T) {
	bothClients(t, func(t *testing.T, opts string) {
		server, secretHits := redirectServer(t)
		port := serverPort(t, server.URL)
		n := newFakeNet()
		n.dns["multi.test"] = addrs("203.0.113.10", "10.0.0.9")

		for _, target := range []string{"http://127.0.0.1:PORT/secret", "http://192.168.1.1:PORT/secret", "http://169.254.169.254:PORT/secret"} {
			out := runFetchWith(t, []string{"*"}, n.setup, fakeRedirect(port, "multi.test", target, opts))
			requireRedirectRefused(t, out, n, strings.SplitN(strings.TrimPrefix(target, "http://"), ":", 2)[0])
		}
		require.Zero(t, secretHits.Load())
	})
}

// DNS rebinding: the target's name answers a public address to the first lookup and a private one
// after. fetch must connect only to an address it checked.
func TestFetchRedirectDNSRebinding(t *testing.T) {
	bothClients(t, func(t *testing.T, opts string) {
		server, _ := redirectServer(t)
		port := serverPort(t, server.URL)
		n := newFakeNet()
		n.dns["pub.test"] = addrs("203.0.113.10")
		n.answers["rebind.test"] = [][]netip.Addr{addrs("203.0.113.20"), addrs("10.0.0.9")}

		out := runFetchWith(t, []string{"*"}, n.setup, fakeRedirect(port, "pub.test", "http://rebind.test:PORT/secret", opts))
		require.False(t, n.dialedAddr("10.0.0.9"), "fetch must never connect to the private answer")
		if out.state == goja.PromiseStateRejected {
			require.Contains(t, out.err, "network access denied")
		}
	})
}

// The same name on another port: the sender's name answers a public address (its connection),
// then a private one, and redirects to itself on another port.
func TestFetchRedirectSameHostOtherPort(t *testing.T) {
	bothClients(t, func(t *testing.T, opts string) {
		server, _ := redirectServer(t)
		port := serverPort(t, server.URL)
		other, otherHits := redirectServer(t)
		otherPort := serverPort(t, other.URL)
		n := newFakeNet()
		n.answers["evil.test"] = [][]netip.Addr{addrs("203.0.113.30"), addrs("10.0.0.9")}

		target := fmt.Sprintf("http://evil.test:%s/secret", otherPort)
		out := runFetchWith(t, []string{"*"}, n.setup, fakeRedirect(port, "evil.test", target, opts))
		requireRedirectRefused(t, out, n, "10.0.0.9")
		require.Zero(t, otherHits.Load())
	})
}
