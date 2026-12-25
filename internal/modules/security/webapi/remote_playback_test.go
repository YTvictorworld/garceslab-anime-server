package webapi

import (
	"net/http/httptest"
	"seanime/internal/security"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRemotePlaybackNeedsPassword(t *testing.T) {
	tests := []struct {
		name     string
		remote   string
		password string
		want     bool
	}{
		{name: "this machine", remote: "127.0.0.1:50000", want: false},
		{name: "this machine over IPv6", remote: "[::1]:50000", want: false},
		{name: "home network 192.168", remote: "192.168.1.20:50000", want: false},
		{name: "home network 10.x", remote: "10.0.0.5:50000", want: false},
		{name: "home network 172.16", remote: "172.16.3.4:50000", want: false},
		{name: "home network IPv6 link-local", remote: "[fe80::1]:50000", want: false},
		{name: "tailnet IPv4", remote: "100.64.1.10:50000", want: true},
		{name: "tailnet IPv6 (a private range, but reachable from anywhere)", remote: "[fd7a:115c:a1e0::5]:50000", want: true},
		{name: "public address", remote: "203.0.113.7:50000", want: true},
		{name: "unreadable address", remote: "", want: true},
		{name: "tailnet with a server password", remote: "100.64.1.10:50000", password: "secret", want: false},
		{name: "public with a server password", remote: "203.0.113.7:50000", password: "secret", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/v1/debrid/stream/start", nil)
			req.RemoteAddr = tt.remote
			assert.Equal(t, tt.want, remotePlaybackNeedsPassword(req, tt.password))
		})
	}
}

// A forwarded address counts only from a trusted proxy: a client can't claim to be on the home
// network with a header.
func TestRemotePlaybackForwardedFor(t *testing.T) {
	t.Cleanup(func() { security.SetRequestBoundaryConfig(nil, "") })

	req := httptest.NewRequest("POST", "/api/v1/debrid/stream/start", nil)
	req.RemoteAddr = "100.64.1.10:50000"
	req.Header.Set("X-Forwarded-For", "192.168.1.20")
	assert.True(t, remotePlaybackNeedsPassword(req, ""), "untrusted proxy: the header is ignored")

	security.SetRequestBoundaryConfig([]string{"127.0.0.1"}, "")
	req = httptest.NewRequest("POST", "/api/v1/debrid/stream/start", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("X-Forwarded-For", "100.64.1.10")
	assert.True(t, remotePlaybackNeedsPassword(req, ""), "trusted proxy forwarding a tailnet client")
	req.Header.Set("X-Forwarded-For", "192.168.1.20")
	assert.False(t, remotePlaybackNeedsPassword(req, ""), "trusted proxy forwarding a home client")
}
