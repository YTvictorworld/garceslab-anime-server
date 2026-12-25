package webapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
)

// Garceslab Anime (#100, PR 1): a stream played through the server (the browser's player, or the
// desktop app's built-in player) from outside the home network needs a server password. The
// tailnet (Tailscale) counts as outside: it reaches the server from anywhere. On the home network
// nothing changes. With a password set, the password middleware has already checked the request.

// errRemotePlaybackPasswordRequired is the answer to a stream start from outside the home network
// on a server without a password. It starts with a code the clients can recognise.
var errRemotePlaybackPasswordRequired = errors.New("PASSWORD_REQUIRED: To watch from outside your home network, set a server password first.")

// isRequestFromOutsideHomeNetwork reports whether the request comes from outside the home
// network: its client address (the proxy's X-Forwarded-For only from a trusted proxy) is a
// tailnet address, or not this machine, a private LAN address or a link-local one. A request without a readable address counts
// as outside.
func isRequestFromOutsideHomeNetwork(req *http.Request) bool {
	view := createRequestBoundaryView(req)
	ip := view.clientIP
	if !ip.IsValid() || isTailscaleIP(ip) {
		// The tailnet's IPv6 range is a private (ULA) one, but it reaches the server from
		// anywhere: outside.
		return true
	}
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

// remotePlaybackNeedsPassword reports whether a stream played through the server must be refused:
// no server password and a request from outside the home network.
func remotePlaybackNeedsPassword(req *http.Request, serverPassword string) bool {
	if strings.TrimSpace(serverPassword) != "" {
		return false
	}
	return isRequestFromOutsideHomeNetwork(req)
}

// GuardRemoteServerPlayback refuses (403, PASSWORD_REQUIRED) a stream played through the server
// from outside the home network when the server has no password.
func (h *Handler) GuardRemoteServerPlayback(c echo.Context) error {
	if h == nil || h.App == nil || !h.App.HasConfig() {
		return nil
	}
	if !remotePlaybackNeedsPassword(c.Request(), h.App.ServerPassword()) {
		return nil
	}
	if logger := h.App.Logger(); logger != nil {
		logger.Warn().Msg("security: refused a stream played through the server from outside the home network: no server password")
	}
	return respondWithAbort(c, http.StatusForbidden, errRemotePlaybackPasswordRequired)
}
