package goja_bindings

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"seanime/internal/security"
	"strings"
	"sync"
	"syscall"

	"github.com/imroc/req/v3"
)

// maxFetchRedirects is how many redirects a fetch follows, req's default.
const maxFetchRedirects = 10

// Garceslab Anime (#302): redirectGuard checks the redirects one fetch follows. Seanime checked
// the allowed domains only on the first URL, so a site on an allowed domain (or anyone able to
// change its answer) could send the extension anywhere, including the machine and the local
// network the server runs on.
//
// Two places check a redirect:
//   - checkRedirect, before the hop is sent: the URL must be http or https, match the allowed
//     domains and pass strict mode, like the first URL.
//   - dialContext, when the hop connects: the address the connection really goes to. A private,
//     loopback, link-local, metadata, CGNAT/Tailscale or NAT64 address (security.IsRedirectSensitiveAddr) is refused on a
//     redirect unless an allowed-domain rule names the hop's host itself ("*" and *.example.com
//     don't count), or the redirect was sent by the host the extension asked for, over a
//     connection that really went to a private address. A hop that reuses a connection this
//     chain opened earlier to a private address is held to the same rule in checkRedirect: no
//     new connection means dialContext doesn't run.
//     This is checked on the address the socket connects to, after DNS, so a name with a public
//     and a private address, a name whose answer changes between two lookups (DNS rebinding) or
//     the same name on another port can't get around it, as a check of the names could.
//
// The first URL keeps its rules: with "*" an extension may still fetch a local address directly.
//
// A fetch builds its own client (newFetchClient), so a guard serves one chain of requests, sent
// one after the other: the state of the hop being sent lives here rather than in the request's
// context, which every hop of a chain shares.
type redirectGuard struct {
	f      *Fetch
	client *req.Client

	mu sync.Mutex
	// hop is the request being sent: 0 is the URL the extension asked for.
	hop int
	// target is the host of the hop being sent, for the errors.
	target string
	// targetNamed: an allowed-domain rule names the hop's host itself.
	targetNamed bool
	// senderPrivate: the redirect was sent by the host the extension asked for, over a connection
	// that went to a private address.
	senderPrivate bool
	// proxyAddr is the proxy the hop goes through, if any: the proxy connects, not fetch.
	proxyAddr string
	// connPrivate is, per host:port connected to, whether every connection to it went to a
	// private address; connAnyPrivate whether at least one did (a later hop may reuse it).
	connPrivate    map[string]bool
	connAnyPrivate map[string]bool
}

func (f *Fetch) newRedirectGuard(client *req.Client) *redirectGuard {
	return &redirectGuard{f: f, client: client, connPrivate: map[string]bool{}, connAnyPrivate: map[string]bool{}}
}

// checkRedirect is the redirect policy of a fetch that follows redirects.
func (g *redirectGuard) checkRedirect(r *http.Request, via []*http.Request) error {
	target := r.URL
	if target.Scheme != "http" && target.Scheme != "https" {
		return fmt.Errorf("network access denied: redirect to '%s' refused, fetch follows only http and https redirects", target.Redacted())
	}
	if !g.f.matchesRules(target, false) {
		return fmt.Errorf("network access denied: redirect to '%s' does not match any allowed domain patterns", target.Redacted())
	}
	if err := security.ValidateOutboundUrl(target.String()); err != nil {
		return fmt.Errorf("network access denied: redirect to '%s': %w", target.Redacted(), err)
	}

	// Only the host the extension asked for (via[0]) may send it on to a private address it
	// didn't name, and only if its connection really went to a private address: a private host
	// named by a rule, reached through a redirect, may not chain the extension further.
	senderPrivate := false
	if len(via) > 0 && via[0].URL != nil && via[len(via)-1].URL != nil {
		sender := via[len(via)-1].URL
		senderPrivate = strings.EqualFold(sender.Hostname(), via[0].URL.Hostname()) && g.connWasPrivate(hostPortKey(sender))
	}
	proxyAddr := ""
	if t := g.client.GetTransport(); t != nil && t.Proxy != nil {
		if p, err := t.Proxy(r); err == nil && p != nil {
			proxyAddr = hostPortKey(p)
		}
	}

	targetNamed := g.f.matchesRules(target, true)

	g.mu.Lock()
	defer g.mu.Unlock()
	// (Re-review of #305) A hop to a host:port this chain already connected to reuses that
	// connection: nothing is dialed, so dialContext never sees it. If any connection to it went to
	// a private address, the hop is held to the same rule here.
	if g.connAnyPrivate[hostPortKey(target)] && !targetNamed && !senderPrivate && proxyAddr == "" {
		return fmt.Errorf("network access denied: redirect to '%s' refused, it leads back to a private or local address this request already reached, which isn't in the allowed domains", target.Redacted())
	}
	g.hop = len(via)
	g.target = target.Host
	g.targetNamed = targetNamed
	g.senderPrivate = senderPrivate
	g.proxyAddr = proxyAddr
	return nil
}

func (g *redirectGuard) connWasPrivate(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.connPrivate[key]
}

// allowAddr reports whether the hop being sent may connect to ip.
func (g *redirectGuard) allowAddr(ip netip.Addr) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.hop == 0 || !security.IsRedirectSensitiveAddr(ip) || g.targetNamed || g.senderPrivate {
		return nil
	}
	return fmt.Errorf("network access denied: redirect to '%s' refused, it leads to the private or local address %s, which isn't in the allowed domains", g.target, ip)
}

// noteConn records where a connection to key (host:port) really went.
func (g *redirectGuard) noteConn(key string, ip netip.Addr) {
	private := security.IsRedirectSensitiveAddr(ip)
	g.mu.Lock()
	defer g.mu.Unlock()
	if prev, seen := g.connPrivate[key]; seen {
		private = prev && private
	}
	g.connPrivate[key] = private
	if security.IsRedirectSensitiveAddr(ip) {
		g.connAnyPrivate[key] = true
	}
}

// dialContext opens the connections of the fetch (both clients: the Chrome TLS handshake runs on
// top of this connection).
func (g *redirectGuard) dialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	key := strings.ToLower(addr)
	g.mu.Lock()
	proxied := g.proxyAddr != "" && g.proxyAddr == key
	g.mu.Unlock()
	if proxied {
		// The proxy connects to the site; what fetch connects to is the proxy.
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}

	if g.f.lookupIP != nil {
		return g.dialWithTestResolver(ctx, network, addr, key)
	}

	d := &net.Dialer{
		// Control runs for every address the dialer tries, after DNS, before connecting.
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			return g.allowAddr(ap.Addr().Unmap())
		},
	}
	conn, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	if ap, err := netip.ParseAddrPort(conn.RemoteAddr().String()); err == nil {
		g.noteConn(key, ap.Addr().Unmap())
	}
	return conn, nil
}

// dialWithTestResolver is dialContext with the test's DNS (Fetch.lookupIP) and address map
// (Fetch.dialAddr); the checks are the same.
func (g *redirectGuard) dialWithTestResolver(ctx context.Context, network, addr, key string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else if ips, err = g.f.lookupIP(ctx, host); err != nil {
		return nil, err
	}
	lastErr := fmt.Errorf("no address for %s", host)
	for _, ip := range ips {
		ip = ip.Unmap()
		if err := g.allowAddr(ip); err != nil {
			lastErr = err
			continue
		}
		ap, err := netip.ParseAddrPort(net.JoinHostPort(ip.String(), port))
		if err != nil {
			return nil, err
		}
		dialTo := ap.String()
		if g.f.dialAddr != nil {
			dialTo = g.f.dialAddr(ap)
		}
		conn, err := (&net.Dialer{}).DialContext(ctx, network, dialTo)
		if err != nil {
			lastErr = err
			continue
		}
		g.noteConn(key, ip)
		return conn, nil
	}
	return nil, lastErr
}

// hostPortKey is u's host and port as the transport dials it (the default port of the scheme
// when u has none), in lower case.
func hostPortKey(u *url.URL) string {
	port := u.Port()
	if port == "" {
		switch u.Scheme {
		case "https":
			port = "443"
		case "socks5", "socks5h":
			port = "1080"
		default:
			port = "80"
		}
	}
	return strings.ToLower(net.JoinHostPort(u.Hostname(), port))
}
