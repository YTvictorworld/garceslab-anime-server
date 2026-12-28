package webapi

// The server-wide middleware of the security module, which internal/handlers/routes.go set up
// before refactor step S-19 (b). The route setup uses them in the same order as before: the
// trusted local boundary, CORS, (logging, recovery,) the client identity; then on /api/v1 the
// server password check, (the profiles,) and the features check.

import (
	"net/http"
	profiles "seanime/internal/modules/profiles/contracts"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

// TrustedLocalRequestMiddleware refuses, on the paths that need it, a request that isn't from a
// trusted origin (local_security.go).
func (h *Handler) TrustedLocalRequestMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return h.trustedLocalRequestMiddleware(next)
}

// CORS is the CORS middleware: the trusted origins (the server's own pages, the access allowlist
// and, with a server password, any origin) may call the server with credentials and the
// server's own headers.
func (h *Handler) CORS() echo.MiddlewareFunc {
	allowHeaders := []string{"Origin", "Content-Type", "Accept", "Cookie", "Authorization",
		"X-Seanime-Token", clientIdHeaderName, clientIdProofHeaderName, clientPlatformHeader,
		profiles.HeaderName, // profiles-hook
		"X-Seanime-Nakama-Token", "X-Seanime-Nakama-Username", "X-Seanime-Nakama-Server-Version", "X-Seanime-Nakama-Peer-Id"}
	trusted := middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOriginFunc: func(origin string) (bool, error) {
			return isTrustedCORSOrigin(origin, h.App.ServerPassword(), h.App.ServerAccessAllowlist()), nil
		},
		AllowHeaders:     allowHeaders,
		ExposeHeaders:    []string{clientIdHeaderName, clientIdProofHeaderName},
		AllowCredentials: true,
	})
	// Garceslab Anime (#100): a playback session's playlists and segments are opened by their
	// own token (bound to the session, its viewer and these paths), never by a cookie, so any
	// origin may fetch them without credentials: the TV's app runs from file:// ("null" origin)
	// and its hls.js asks for them across origins.
	playbackLinks := middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: []string{"*"},
		AllowMethods: []string{http.MethodGet, http.MethodHead, http.MethodOptions},
		AllowHeaders: allowHeaders,
	})
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		withTrusted, withPlaybackLinks := trusted(next), playbackLinks(next)
		return func(c echo.Context) error {
			if strings.HasPrefix(c.Request().URL.Path, PlaybackHLSPrefix) {
				return withPlaybackLinks(c)
			}
			return withTrusted(c)
		}
	}
}

// PlaybackHLSPrefix is where a playback session's playlists and segments are served (#100).
const PlaybackHLSPrefix = "/api/v1/playback/hls/"

// ClientIdentityMiddleware resolves the request's client id (signed header, trusted claimed
// header or the cookie; a new one otherwise), refreshes the client id cookie, answers the signed
// client id in the headers and puts the client id and platform in the context.
func (h *Handler) ClientIdentityMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	app := h.App
	return func(c echo.Context) error {
		req := c.Request()
		cookie, err := c.Cookie(clientIdCookieName)
		cookieClientID := ""
		if err == nil {
			cookieClientID = strings.TrimSpace(cookie.Value)
		}
		clientID := resolveClientIdFromRequest(app, req, cookieClientID)
		// Garceslab Anime: whether the request named its client (header or cookie) or gets a new
		// id now (a native video player sends neither: RequestPresentedClientID).
		c.Set(clientIdPresentedKey, clientID != "")

		// A playback session's playlist or segment request that named no client (a native HLS
		// player) gets no new identity cookie: the player could keep it and later look like
		// another device, and each segment would mint one. Its token stands for its device.
		quietLink := clientID == "" && strings.HasPrefix(req.URL.Path, PlaybackHLSPrefix)

		if clientID == "" {
			clientID = uuid.New().String()
		}

		if !quietLink && (err != nil || cookie == nil || strings.TrimSpace(cookie.Value) != clientID) {
			newCookie := new(http.Cookie)
			newCookie.Name = clientIdCookieName
			newCookie.Value = clientID
			newCookie.HttpOnly = true
			newCookie.Expires = time.Now().Add(24 * time.Hour)
			newCookie.Path = "/"
			newCookie.Domain = ""
			newCookie.SameSite = http.SameSiteLaxMode
			newCookie.Secure = requestUsesTrustedHTTPS(req)

			c.SetCookie(newCookie)
		}

		if !quietLink {
			setClientIdentityHeaders(c.Response().Header(), app, clientID)
		}

		c.Set(clientIdCookieName, clientID)
		c.Set(clientPlatformHeader, getClientPlatformFromRequest(req))

		return next(c)
	}
}
