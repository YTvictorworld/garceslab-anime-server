package webapi

import (
	"net/netip"

	"github.com/labstack/echo/v4"
)

// Network is where a request comes from, for choices that differ at home and away (plan #100,
// §4.2 and §12): the default playback quality is the original on the home network and Auto over
// the tailnet and the internet. It changes no access rule: the tailnet still counts as home for
// access (isTrustedLocalClient).
type Network string

const (
	// NetworkLAN is the home network: loopback, private and link-local addresses.
	NetworkLAN Network = "lan"
	// NetworkTailnet is Tailscale: 100.64.0.0/10 and fd7a:115c:a1e0::/48.
	NetworkTailnet Network = "tailnet"
	// NetworkInternet is anything else, and an address that can't be read.
	NetworkInternet Network = "internet"
)

// ClassifyNetwork says which network an address belongs to. Tailscale's IPv6 range is inside
// the private fc00::/7, so it is checked first.
func ClassifyNetwork(addr netip.Addr) Network {
	addr = addr.Unmap()
	switch {
	case !addr.IsValid():
		return NetworkInternet
	case isTailscaleIP(addr):
		return NetworkTailnet
	case addr.IsLoopback(), addr.IsPrivate(), addr.IsLinkLocalUnicast():
		return NetworkLAN
	}
	return NetworkInternet
}

// RequestNetwork is the network of the request's client: the connection's address, or the
// leftmost X-Forwarded-For only when the connection comes from a trusted proxy (the same view as
// the access checks), never a header from anyone else.
func RequestNetwork(c echo.Context) Network {
	if c == nil {
		return NetworkInternet
	}
	return ClassifyNetwork(createRequestBoundaryView(c.Request()).clientIP)
}
