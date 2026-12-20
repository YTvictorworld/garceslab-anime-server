package security

import (
	"net/netip"
	"testing"
)

func TestValidateOutboundURL(t *testing.T) {
	t.Cleanup(func() {
		SetSecureMode("")
	})

	t.Run("allows localhost outside strict mode", func(t *testing.T) {
		SetSecureMode("")
		if err := ValidateOutboundUrl("http://127.0.0.1:8080"); err != nil {
			t.Fatalf("expected localhost to be allowed outside strict mode: %v", err)
		}
	})

	t.Run("blocks localhost in strict mode", func(t *testing.T) {
		SetSecureMode(SecureModeStrict)
		if err := ValidateOutboundUrl("http://localhost:8080"); err == nil {
			t.Fatal("expected localhost to be blocked in strict mode")
		}
	})

	t.Run("blocks loopback ip in strict mode", func(t *testing.T) {
		SetSecureMode(SecureModeStrict)
		if err := ValidateOutboundUrl("http://127.0.0.1:8080"); err == nil {
			t.Fatal("expected loopback ip to be blocked in strict mode")
		}
	})

	t.Run("blocks private ip in strict mode", func(t *testing.T) {
		SetSecureMode(SecureModeStrict)
		if err := ValidateOutboundUrl("http://192.168.1.10:8080"); err == nil {
			t.Fatal("expected private ip to be blocked in strict mode")
		}
	})

	t.Run("allows public ip in strict mode", func(t *testing.T) {
		SetSecureMode(SecureModeStrict)
		if err := ValidateOutboundUrl("https://1.1.1.1"); err != nil {
			t.Fatalf("expected public ip to be allowed in strict mode: %v", err)
		}
	})
}

// Garceslab Anime (#302): the addresses strict mode treats as private (unchanged), and those a
// redirect may not send an extension to, CGNAT (Tailscale) and NAT64 included.
func TestPrivateAndRedirectSensitiveAddrs(t *testing.T) {
	cases := []struct {
		addr              string
		private, redirect bool
	}{
		{"127.0.0.1", true, true},
		{"::1", true, true},
		{"10.1.2.3", true, true},
		{"172.16.0.1", true, true},
		{"192.168.1.1", true, true},
		{"169.254.169.254", true, true},
		{"fe80::1", true, true},
		{"fd00::1", true, true},
		{"0.0.0.0", true, true},
		{"::ffff:127.0.0.1", true, true},
		{"100.64.0.1", false, true}, // CGNAT / Tailscale: strict mode unchanged
		{"100.100.100.100", false, true},
		{"100.127.255.254", false, true},
		{"100.63.255.255", false, false},    // just below 100.64.0.0/10
		{"100.128.0.1", false, false},       // just above
		{"64:ff9b::7f00:1", false, true},    // NAT64 of 127.0.0.1
		{"64:ff9b::a9fe:a9fe", false, true}, // NAT64 of 169.254.169.254
		{"64:ff9b::c0a8:101", false, true},  // NAT64 of 192.168.1.1
		{"64:ff9b::6440:1", false, true},    // NAT64 of 100.64.0.1
		{"64:ff9b::808:808", false, false},  // NAT64 of 8.8.8.8
		{"198.18.0.1", false, false},        // benchmarking range, used by fake-ip proxies: left alone
		{"1.1.1.1", false, false},
		{"8.8.8.8", false, false},
		{"2606:4700::1111", false, false},
	}
	for _, c := range cases {
		a := netip.MustParseAddr(c.addr)
		if got := IsPrivateNetworkAddr(a); got != c.private {
			t.Errorf("IsPrivateNetworkAddr(%s) = %v, want %v", c.addr, got, c.private)
		}
		if got := IsRedirectSensitiveAddr(a); got != c.redirect {
			t.Errorf("IsRedirectSensitiveAddr(%s) = %v, want %v", c.addr, got, c.redirect)
		}
	}
}

// Strict mode is unchanged for CGNAT and NAT64 addresses: extending it is an open owner decision.
func TestValidateOutboundURLStrictLeavesCGNATAndNAT64(t *testing.T) {
	t.Cleanup(func() { SetSecureMode("") })
	SetSecureMode(SecureModeStrict)
	for _, u := range []string{"http://100.64.0.1/", "http://[64:ff9b::7f00:1]/", "https://1.1.1.1/"} {
		if err := ValidateOutboundUrl(u); err != nil {
			t.Errorf("expected %s to stay allowed in strict mode: %v", u, err)
		}
	}
}
