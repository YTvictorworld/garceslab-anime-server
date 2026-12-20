package handlers

// Refactor step S-19 (b): the bridges from the modules' routes to the legacy handlers that
// haven't moved yet. internal/host passes them as the modules' ports; each one goes away when the
// code it calls moves into its module.

import (
	"net/http"
	"seanime/internal/core"
	"seanime/internal/database/models"
	"seanime/internal/security"

	"github.com/labstack/echo/v4"
)

// LegacySecurity is the legacy request checks (local_security.go, strict_security.go,
// abuse_limits.go, client_identity.go) as the modules' routes ask for them.
type LegacySecurity struct {
	h *Handler
}

// NewLegacySecurity returns the legacy request checks of app.
func NewLegacySecurity(app *core.App) *LegacySecurity {
	return &LegacySecurity{h: &Handler{App: app}}
}

// GuardStrictLocalOnlyAction refuses a request that isn't from this machine in strict mode.
func (s *LegacySecurity) GuardStrictLocalOnlyAction(c echo.Context) error {
	return s.h.guardStrictLocalOnlyAction(c)
}

// GuardStrictFilesystemPath refuses, in strict mode, a folder outside the allowed roots.
func (s *LegacySecurity) GuardStrictFilesystemPath(c echo.Context, path string) error {
	return s.h.guardStrictFilesystemPath(c, path)
}

// GuardPrivilegedLocalExecution refuses a request that may not run programs on this machine.
func (s *LegacySecurity) GuardPrivilegedLocalExecution(c echo.Context) error {
	return s.h.guardPrivilegedLocalExecution(c)
}

// IsStrictModeSensitive reports whether the status must leave out the private parts.
func (s *LegacySecurity) IsStrictModeSensitive(r *http.Request) bool {
	return isStrictModeSensitive(r, s.h.App.Config.Server.Password)
}

// GuardWebsocket runs the checks of the event websocket before its upgrade: the upgrade and
// failed-login rate limits, the server password (the token query parameter) and, without a
// password, the page's origin. handled is true when it answered the request.
func (s *LegacySecurity) GuardWebsocket(c echo.Context) (bool, error) {
	app := s.h.App
	req := c.Request()
	if !websocketUpgradeRateLimits.allow(websocketUpgradeRateLimitKey(req), maxWebsocketAttemptsPerWindow, websocketUpgradeWindow) {
		return true, c.JSON(http.StatusTooManyRequests, NewErrorResponse(errTooManyRequests))
	}

	// When a server password is set, require auth via query param
	if app.Config.Server.Password != "" {
		token := c.QueryParam("token")
		if token != app.ServerPasswordHash {
			authKey := authFailureRateLimitKey(req)
			if !authFailureRateLimits.allow(authKey, maxAuthFailuresPerWindow, authFailureWindow) {
				return true, c.JSON(http.StatusTooManyRequests, NewErrorResponse(errTooManyAuthenticationAttempts))
			}
			return true, c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		}

		authFailureRateLimits.reset(authFailureRateLimitKey(req))
	}

	if app.Config.Server.Password == "" {
		if !security.IsLax() && reqHasOriginMetadata(req) && !isRequestFromTrustedOrigin(req) && !isRequestFromAllowlistedOrigin(req, app.Config.Server.AccessAllowlist) {
			return true, c.JSON(http.StatusForbidden, NewErrorResponse(errPrivilegedExecutionDenied))
		}
	}
	return false, nil
}

// WebsocketOriginPermitted is the websocket upgrade's origin check.
func (s *LegacySecurity) WebsocketOriginPermitted(r *http.Request) bool {
	return isRequestPermitted(r, s.h.App.Config.Server.Password, s.h.App.Config.Server.AccessAllowlist)
}

// ContextClientID is the request's client id (the client identity middleware's, else the cookie).
func (s *LegacySecurity) ContextClientID(c echo.Context) string { return getContextClientId(c) }

// ContextClientPlatform is the request's client platform.
func (s *LegacySecurity) ContextClientPlatform(c echo.Context) string {
	return getClientPlatformFromContext(c)
}

// ClientIdentityProof signs a client id (the websocket's identity event).
func (s *LegacySecurity) ClientIdentityProof(clientID string) string {
	return generateClientIdentityProof(s.h.App, clientID)
}

// LegacyProfileHooks is the per-profile parts of the global routes (profiles_hooks.go) as the
// modules' routes ask for them.
type LegacyProfileHooks struct {
	h *Handler
}

// NewLegacyProfileHooks returns the profile hooks of app.
func NewLegacyProfileHooks(app *core.App) *LegacyProfileHooks {
	return &LegacyProfileHooks{h: &Handler{App: app}}
}

// TagWebsocketProfile routes the events of the request's profile to a new websocket.
func (p *LegacyProfileHooks) TagWebsocketProfile(c echo.Context, connID string) {
	p.h.tagWebsocketProfile(c, connID)
}

// ProfileTheme is the request's profile's theme (false: the global one applies).
func (p *LegacyProfileHooks) ProfileTheme(c echo.Context) (*models.Theme, bool) {
	return p.h.profileTheme(c)
}

// SaveProfileTheme saves the theme for the request's profile and answers (false: none).
func (p *LegacyProfileHooks) SaveProfileTheme(c echo.Context, t *models.Theme) (bool, error) {
	return p.h.saveProfileTheme(c, t)
}

// NewStatus returns the server status of the request, which the system module builds since
// refactor step S-19 (b) (nil before the routes are mounted with it).
func (h *Handler) NewStatus(c echo.Context) any {
	if h.status == nil {
		return nil
	}
	return h.status(c)
}
