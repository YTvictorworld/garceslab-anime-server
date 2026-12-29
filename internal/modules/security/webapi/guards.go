package webapi

// The security module's checks as the other modules' routes ask for them (each module's webapi
// declares the ones it uses in its Security interface; internal/host passes this handler). A
// guard answers the request itself (403, 401 or 429) and returns an error when it refuses it; the
// other methods only answer a question. They call the checks of local_security.go,
// strict_security.go, abuse_limits.go and client_identity.go, which refactor step S-19 (b) moved
// here from internal/handlers.

import (
	"net/http"
	"seanime/internal/database/models"
	"seanime/internal/security"
	"seanime/internal/shared/httpx"
	"strings"

	"github.com/labstack/echo/v4"
)

// ErrGuardResponseWritten is the error a guard returns when it refused the request and wrote the
// answer.
var ErrGuardResponseWritten = errGuardResponseWritten

// GuardStrictLocalOnlyAction refuses a request that isn't from this machine in strict mode.
func (h *Handler) GuardStrictLocalOnlyAction(c echo.Context) error {
	return h.guardStrictLocalOnlyAction(c)
}

// GuardStrictFilesystemPath refuses, in strict mode, a folder outside the allowed roots.
func (h *Handler) GuardStrictFilesystemPath(c echo.Context, path string) error {
	return h.guardStrictFilesystemPath(c, path)
}

// GuardStrictSettingsMutation refuses, in strict mode, a settings change of the library folders
// or the manga source from another machine.
func (h *Handler) GuardStrictSettingsMutation(c echo.Context, prev *models.Settings, nextLibrary *models.LibrarySettings, nextManga *models.MangaSettings) error {
	return h.guardStrictSettingsMutation(c, prev, nextLibrary, nextManga)
}

// GuardStrictMediastreamRootMutation refuses, in strict mode, a change of the transcoding
// folders from another machine.
func (h *Handler) GuardStrictMediastreamRootMutation(c echo.Context, prev *models.MediastreamSettings, next *models.MediastreamSettings) error {
	return h.guardStrictMediastreamRootMutation(c, prev, next)
}

// GuardStrictTorrentstreamRootMutation refuses, in strict mode, a change of the torrent streaming
// download folder from another machine.
func (h *Handler) GuardStrictTorrentstreamRootMutation(c echo.Context, prev *models.TorrentstreamSettings, next *models.TorrentstreamSettings) error {
	return h.guardStrictTorrentstreamRootMutation(c, prev, next)
}

// GuardPrivilegedSettingsMutation refuses a change of the settings that run programs (the media
// players, the torrent clients) from an untrusted request.
func (h *Handler) GuardPrivilegedSettingsMutation(c echo.Context, prev *models.Settings, nextMedia *models.MediaPlayerSettings, nextTorrent *models.TorrentSettings) error {
	return h.guardPrivilegedSettingsMutation(c, prev, nextMedia, nextTorrent)
}

// GuardPrivilegedMediastreamSettingsMutation refuses a change of the transcoding settings that
// run programs (FFmpeg, hardware acceleration) from an untrusted request.
func (h *Handler) GuardPrivilegedMediastreamSettingsMutation(c echo.Context, prev *models.MediastreamSettings, next *models.MediastreamSettings) error {
	return h.guardPrivilegedMediastreamSettingsMutation(c, prev, next)
}

// GuardPrivilegedMediastream refuses the transcoder to an untrusted request while it runs custom
// programs.
func (h *Handler) GuardPrivilegedMediastream(c echo.Context, settings *models.MediastreamSettings) error {
	return h.guardPrivilegedMediastream(c, settings)
}

// GuardPrivilegedExtensionManagement refuses installing, changing or running extensions to a
// request with neither the server password nor a trusted local origin.
func (h *Handler) GuardPrivilegedExtensionManagement(c echo.Context) error {
	return h.guardPrivilegedExtensionManagement(c)
}

// GuardPrivilegedLocalExecution refuses a request that may not run programs on this machine.
func (h *Handler) GuardPrivilegedLocalExecution(c echo.Context) error {
	return h.guardPrivilegedLocalExecution(c)
}

// GuardMediaConsumption refuses a request that may not consume media.
func (h *Handler) GuardMediaConsumption(c echo.Context) error {
	return h.guardMediaConsumption(c)
}

// CanConsumeMedia reports whether the request may consume media (the profile hooks' check).
func (h *Handler) CanConsumeMedia(r *http.Request) bool {
	return canConsumeMedia(r, h.App.ServerPassword(), h.App.ServerAccessAllowlist())
}

// MediaConsumptionDenied returns the 403 error for a request that may not consume media (nil if
// it may), without answering: the direct stream's byte handler writes it as plain text.
func (h *Handler) MediaConsumptionDenied(r *http.Request) error {
	if h.App != nil && h.App.HasConfig() && !canConsumeMedia(r, h.App.ServerPassword(), h.App.ServerAccessAllowlist()) {
		return errPrivilegedExecutionDenied
	}
	return nil
}

// IsStrictModeSensitive reports whether the status must leave out the private parts.
func (h *Handler) IsStrictModeSensitive(r *http.Request) bool {
	return isStrictModeSensitive(r, h.App.ServerPassword())
}

// GuardWebsocket runs the checks of the event websocket before its upgrade: the upgrade and
// failed-login rate limits, the server password (the token query parameter) and, without a
// password, the page's origin. handled is true when it answered the request. (Before refactor
// step S-19 (b) these were the first lines of the websocket handler.)
func (h *Handler) GuardWebsocket(c echo.Context) (bool, error) {
	req := c.Request()
	if !h.websocketUpgradeRateLimits.allow(websocketUpgradeRateLimitKey(req), maxWebsocketAttemptsPerWindow, websocketUpgradeWindow) {
		return true, httpx.StatusError(c, http.StatusTooManyRequests, errTooManyRequests)
	}

	// When a server password is set, require auth via query param
	if h.App.ServerPassword() != "" {
		token := c.QueryParam("token")
		if token != h.App.ServerPasswordHash() {
			authKey := authFailureRateLimitKey(req)
			if !h.authFailureRateLimits.allow(authKey, maxAuthFailuresPerWindow, authFailureWindow) {
				return true, httpx.StatusError(c, http.StatusTooManyRequests, errTooManyAuthenticationAttempts)
			}
			return true, c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		}

		h.authFailureRateLimits.reset(authFailureRateLimitKey(req))
	}

	if h.App.ServerPassword() == "" {
		if !security.IsLax() && reqHasOriginMetadata(req) && !isRequestFromTrustedOrigin(req) && !isRequestFromAllowlistedOrigin(req, h.App.ServerAccessAllowlist()) {
			return true, httpx.StatusError(c, http.StatusForbidden, errPrivilegedExecutionDenied)
		}
	}
	return false, nil
}

// WebsocketOriginPermitted is the websocket upgrade's origin check.
func (h *Handler) WebsocketOriginPermitted(r *http.Request) bool {
	return isRequestPermitted(r, h.App.ServerPassword(), h.App.ServerAccessAllowlist())
}

// ContextClientID is the request's client id (the client identity middleware's, else the cookie).
func (h *Handler) ContextClientID(c echo.Context) string { return getContextClientId(c) }

// ContextClientPlatform is the request's client platform.
func (h *Handler) ContextClientPlatform(c echo.Context) string {
	return getClientPlatformFromContext(c)
}

// RequestClientID returns the client id the client identity middleware resolved ("" if none):
// signed header, trusted claimed header or the HttpOnly cookie.
func (h *Handler) RequestClientID(c echo.Context) string { return RequestClientID(c) }

// RequestClientIDOr returns the request's client id, or the client id the request claims when
// the middleware resolved none.
func (h *Handler) RequestClientIDOr(c echo.Context, claimed string) string {
	return getRequestClientId(c, claimed)
}

// RequestPlatform returns the client platform the client identity middleware set, as it set it.
func (h *Handler) RequestPlatform(c echo.Context) string { return RequestClientPlatform(c) }

// ClientIdentityProof signs a client id (the websocket's identity event, the tests' clients).
func (h *Handler) ClientIdentityProof(clientID string) string {
	return generateClientIdentityProof(h.App, clientID)
}

// RequestUsesTrustedHTTPS reports whether the request reached the server over trusted HTTPS (the
// Secure flag of the cookies).
func (h *Handler) RequestUsesTrustedHTTPS(r *http.Request) bool { return requestUsesTrustedHTTPS(r) }

// RequestClientID returns the client id resolved by the client identity middleware (signed
// header, trusted claimed header, or the HttpOnly cookie).
func RequestClientID(c echo.Context) string {
	id, _ := c.Get(clientIdCookieName).(string)
	return strings.TrimSpace(id)
}

// clientIdPresentedKey marks whether the request named its client id (header or cookie).
const clientIdPresentedKey = "garceslab-client-id-presented"

// RequestPresentedClientID is the client id the request itself named (its header or cookie), or
// "" when the middleware made a new one for it (a native video player sends neither).
func RequestPresentedClientID(c echo.Context) string {
	if presented, _ := c.Get(clientIdPresentedKey).(bool); !presented {
		return ""
	}
	return RequestClientID(c)
}

// RequestClientPlatform returns the client platform set by the client identity middleware.
func RequestClientPlatform(c echo.Context) string {
	p, _ := c.Get(clientPlatformHeader).(string)
	return p
}

// RequestUsesTrustedHTTPS reports whether the request reached the server over trusted HTTPS.
func RequestUsesTrustedHTTPS(r *http.Request) bool { return requestUsesTrustedHTTPS(r) }

// Header names of the client identity, for the tests of the routes that need a signed client.
const (
	ClientIDHeader      = clientIdHeaderName
	ClientIDProofHeader = clientIdProofHeaderName
	// ClientTabHeader is the header with which a web tab asks for a client id of its own (#397).
	ClientTabHeader = clientTabHeaderName
	// ClientIDCookie is the cookie that holds the browser's client id.
	ClientIDCookie = clientIdCookieName
)
