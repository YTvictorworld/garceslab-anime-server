package webapi

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

func TestClassifyNetwork(t *testing.T) {
	for addr, want := range map[string]Network{
		"127.0.0.1":           NetworkLAN,
		"::1":                 NetworkLAN,
		"192.168.1.20":        NetworkLAN,
		"10.0.0.5":            NetworkLAN,
		"172.16.4.4":          NetworkLAN,
		"172.31.255.255":      NetworkLAN,
		"169.254.10.1":        NetworkLAN,
		"fe80::1":             NetworkLAN,
		"fd00::1":             NetworkLAN,
		"::ffff:192.168.1.20": NetworkLAN,
		"100.64.0.1":          NetworkTailnet,
		"100.101.102.103":     NetworkTailnet,
		"100.127.255.254":     NetworkTailnet,
		"fd7a:115c:a1e0::1":   NetworkTailnet,
		"::ffff:100.70.1.1":   NetworkTailnet,
		"100.63.255.255":      NetworkInternet,
		"100.128.0.1":         NetworkInternet,
		"172.32.0.1":          NetworkInternet,
		"8.8.8.8":             NetworkInternet,
		"192.0.2.10":          NetworkInternet,
		"2001:db8::1":         NetworkInternet,
		"fd7a:115c:a1e1::1":   NetworkLAN, // a private address next to Tailscale's range
	} {
		require.Equal(t, want, ClassifyNetwork(netip.MustParseAddr(addr)), addr)
	}
	require.Equal(t, NetworkInternet, ClassifyNetwork(netip.Addr{}))
}

// The network comes from the connection's own address; a forwarded header counts only from a
// trusted proxy, so a device can't claim to be at home.
func TestRequestNetwork(t *testing.T) {
	e := echo.New()
	network := func(remote string, headers map[string]string) Network {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
		req.RemoteAddr = remote
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		return RequestNetwork(e.NewContext(req, httptest.NewRecorder()))
	}
	require.Equal(t, NetworkLAN, network("192.168.1.20:5000", nil))
	require.Equal(t, NetworkTailnet, network("100.90.1.2:5000", nil))
	require.Equal(t, NetworkInternet, network("192.0.2.10:5000", nil))
	require.Equal(t, NetworkInternet, network("192.0.2.10:5000", map[string]string{"X-Forwarded-For": "192.168.1.20"}),
		"a header from an untrusted peer is ignored")
	require.Equal(t, NetworkTailnet, network("100.90.1.2:5000", map[string]string{"X-Forwarded-For": "127.0.0.1"}))
	require.Equal(t, NetworkInternet, network("garbage", nil))
	require.Equal(t, NetworkInternet, RequestNetwork(nil))
}
