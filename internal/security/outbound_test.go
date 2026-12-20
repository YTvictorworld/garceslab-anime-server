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

// Garceslab Anime (#302): the addresses strict mode and the extensions' redirects treat as
// private, CGNAT (Tailscale) and NAT64 included.
func TestIsPrivateNetworkAddr(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1":          true,
		"::1":                true,
		"10.1.2.3":           true,
		"172.16.0.1":         true,
		"192.168.1.1":        true,
		"169.254.169.254":    true,
		"fe80::1":            true,
		"fd00::1":            true,
		"0.0.0.0":            true,
		"::ffff:127.0.0.1":   true,
		"100.64.0.1":         true, // CGNAT / Tailscale
		"100.100.100.100":    true,
		"100.127.255.254":    true,
		"100.63.255.255":     false, // just below 100.64.0.0/10
		"100.128.0.1":        false, // just above
		"64:ff9b::7f00:1":    true,  // NAT64 of 127.0.0.1
		"64:ff9b::a9fe:a9fe": true,  // NAT64 of 169.254.169.254
		"64:ff9b::c0a8:101":  true,  // NAT64 of 192.168.1.1
		"64:ff9b::6440:1":    true,  // NAT64 of 100.64.0.1
		"64:ff9b::808:808":   false, // NAT64 of 8.8.8.8
		"1.1.1.1":            false,
		"8.8.8.8":            false,
		"2606:4700::1111":    false,
	}
	for a, want := range cases {
		if got := IsPrivateNetworkAddr(netip.MustParseAddr(a)); got != want {
			t.Errorf("IsPrivateNetworkAddr(%s) = %v, want %v", a, got, want)
		}
	}
}

func TestValidateOutboundURLStrictCGNATAndNAT64(t *testing.T) {
	t.Cleanup(func() { SetSecureMode("") })
	SetSecureMode(SecureModeStrict)
	for _, u := range []string{"http://100.64.0.1/", "http://[64:ff9b::7f00:1]/", "http://[64:ff9b::a9fe:a9fe]/"} {
		if err := ValidateOutboundUrl(u); err == nil {
			t.Errorf("expected %s to be blocked in strict mode", u)
		}
	}
	for _, u := range []string{"https://1.1.1.1/", "http://[64:ff9b::808:808]/"} {
		if err := ValidateOutboundUrl(u); err != nil {
			t.Errorf("expected %s to be allowed in strict mode: %v", u, err)
		}
	}
}
