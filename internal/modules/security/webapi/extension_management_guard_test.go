package webapi

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/host/legacyapp"
	"seanime/internal/security"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The guard every extension route calls (installing, changing, uninstalling, reloading and
// running extensions, granting plugin permissions) after reading its body (#348). The route
// golden can't see it (its requests have a body that doesn't parse), so these tests lock what it
// lets through: removing the guard, or one of its two checks, fails them.

func TestGuardPrivilegedExtensionManagement(t *testing.T) {
	tests := []struct {
		name       string
		secureMode string
		password   string
		remoteAddr string
		host       string
		origin     string
		// wantErr is the error message of the 403 answer ("" when the guard lets it through).
		wantErr string
	}{
		{
			name:       "the server's own web page, no password",
			remoteAddr: "127.0.0.1:51111",
			host:       "127.0.0.1:43211",
			origin:     "http://127.0.0.1:43211",
		},
		{
			name:       "the TV app on the home network (no Origin), no password",
			remoteAddr: "192.168.1.20:51111",
			host:       "192.168.1.10:43211",
			wantErr:    errPrivilegedExecutionDenied.Error(),
		},
		{
			name:       "a page of another site, no password",
			remoteAddr: "192.168.1.20:51111",
			host:       "192.168.1.10:43211",
			origin:     "https://evil.example",
			wantErr:    errPrivilegedExecutionDenied.Error(),
		},
		{
			name:       "the web page over Tailscale, no password",
			remoteAddr: "100.64.0.20:51111",
			host:       "100.64.0.10:43211",
			origin:     "http://100.64.0.10:43211",
		},
		{
			name:       "a page of another site, with a server password",
			password:   "configured",
			remoteAddr: "192.168.1.20:51111",
			host:       "192.168.1.10:43211",
			origin:     "https://evil.example",
		},
		{
			name:       "strict: the server's own web page",
			secureMode: security.SecureModeStrict,
			remoteAddr: "127.0.0.1:51111",
			host:       "127.0.0.1:43211",
			origin:     "http://127.0.0.1:43211",
		},
		{
			// Strict mode is also hardened: without a password only this machine's own web
			// page (loopback) may manage extensions.
			name:       "strict: the web page over Tailscale, no password",
			secureMode: security.SecureModeStrict,
			remoteAddr: "100.64.0.20:51111",
			host:       "100.64.0.10:43211",
			origin:     "http://100.64.0.10:43211",
			wantErr:    errPrivilegedExecutionDenied.Error(),
		},
		{
			name:       "strict: the web page over Tailscale with the password (the tailnet counts as local)",
			secureMode: security.SecureModeStrict,
			password:   "configured",
			remoteAddr: "100.64.0.20:51111",
			host:       "100.64.0.10:43211",
			origin:     "http://100.64.0.10:43211",
		},
		{
			name:       "strict: the TV app on the home network with the password (no Origin)",
			secureMode: security.SecureModeStrict,
			password:   "configured",
			remoteAddr: "192.168.1.20:51111",
			host:       "192.168.1.10:43211",
			wantErr:    errStrictLocalOnlyDenied.Error(),
		},
		{
			name:       "strict: a public client faking the local web page, with the password",
			secureMode: security.SecureModeStrict,
			password:   "configured",
			remoteAddr: "203.0.113.10:51111",
			host:       "127.0.0.1:43211",
			origin:     "http://127.0.0.1:43211",
			wantErr:    errStrictLocalOnlyDenied.Error(),
		},
		{
			name:       "hardened: a public client faking the local web page, no password",
			secureMode: security.SecureModeHardened,
			remoteAddr: "203.0.113.10:51111",
			host:       "127.0.0.1:43211",
			origin:     "http://127.0.0.1:43211",
			wantErr:    errPrivilegedExecutionDenied.Error(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			security.SetSecureMode(tt.secureMode)
			t.Cleanup(func() { security.SetSecureMode("") })

			cfg := &core.Config{}
			cfg.Server.Password = tt.password
			h := NewHandler(Deps{App: legacyapp.New(&core.App{Config: cfg})})

			req := httptest.NewRequest(http.MethodPost, "/api/v1/extensions/external/install", nil)
			req.RemoteAddr = tt.remoteAddr
			req.Host = tt.host
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()
			c := echo.New().NewContext(req, rec)

			// The exported guard the extensions module gets (internal/host wires it).
			err := h.GuardPrivilegedExtensionManagement(c)
			if tt.wantErr == "" {
				require.NoError(t, err)
				assert.Equal(t, http.StatusOK, rec.Code, "nothing written: the route goes on")
				assert.Empty(t, rec.Body.String())
				return
			}
			require.ErrorIs(t, err, errGuardResponseWritten, "the guard answered: the route must stop")
			assert.Equal(t, http.StatusForbidden, rec.Code)
			assert.Contains(t, rec.Body.String(), tt.wantErr)
		})
	}
}

// Without a configuration (an App built by hand) the guard checks nothing, as the other guards.
func TestGuardPrivilegedExtensionManagementWithoutConfig(t *testing.T) {
	h := NewHandler(Deps{App: legacyapp.New(&core.App{})})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/extensions/external/install", nil)
	req.RemoteAddr = "203.0.113.10:51111"
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()

	require.NoError(t, h.GuardPrivilegedExtensionManagement(echo.New().NewContext(req, rec)))
	assert.Equal(t, http.StatusOK, rec.Code)
}
