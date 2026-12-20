package security

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

func ValidateOutboundUrl(rawURL string) error {
	if !IsStrict() {
		return nil
	}

	parsed, err := url.Parse(rawURL)
	if err != nil {
		return err
	}

	host := strings.TrimSpace(parsed.Hostname())
	if host == "" {
		return fmt.Errorf("missing host")
	}

	if strings.EqualFold(host, "localhost") {
		return fmt.Errorf("private network access denied: host '%s' resolves to localhost", host)
	}

	if addr, err := netip.ParseAddr(host); err == nil {
		if isPrivateNetworkAddr(addr) {
			return fmt.Errorf("private network access denied: host '%s' is not reachable from strict mode", host)
		}
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil
	}

	for _, addr := range addrs {
		if isPrivateNetworkAddr(addr) {
			return fmt.Errorf("private network access denied: host '%s' resolves to a private address", host)
		}
	}

	return nil
}

// IsPrivateNetworkAddr reports whether addr is a loopback, private, link-local, multicast or
// unspecified address: one strict mode does not let outbound requests reach.
func IsPrivateNetworkAddr(addr netip.Addr) bool {
	return isPrivateNetworkAddr(addr)
}

func isPrivateNetworkAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified()
}

var (
	// sharedAddressSpace is 100.64.0.0/10 (RFC 6598): carrier-grade NAT, and the addresses of a
	// Tailscale network. Not reachable from the internet.
	sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")
	// nat64Prefix is 64:ff9b::/96 (RFC 6052): an IPv6 address carrying an IPv4 one in its last 32
	// bits, translated to that IPv4 address by a NAT64 gateway.
	nat64Prefix = netip.MustParsePrefix("64:ff9b::/96")
)

// Garceslab Anime (#302): IsRedirectSensitiveAddr reports whether a site must not be able to
// send an extension's request to addr with a redirect: a private network address
// (IsPrivateNetworkAddr), a shared (CGNAT, Tailscale) address, or a NAT64 address carrying one of
// those IPv4 addresses. Strict mode keeps IsPrivateNetworkAddr: whether it should also refuse
// CGNAT and NAT64 addresses (a Tailscale peer, for one) is the owner's decision, still open.
func IsRedirectSensitiveAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	if nat64Prefix.Contains(addr) {
		b := addr.As16()
		addr = netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]})
	}
	return isPrivateNetworkAddr(addr) || sharedAddressSpace.Contains(addr)
}
