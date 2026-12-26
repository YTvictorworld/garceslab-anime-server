package webapi

import (
	"errors"
	"net/http"
	"seanime/internal/shared/httpx"
	"strings"

	"github.com/labstack/echo/v4"
)

func (h *Handler) OptionalAuthMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if h.App.ServerPassword() == "" {
			return next(c)
		}

		req := c.Request()
		authKey := authFailureRateLimitKey(req)

		path := req.URL.Path
		passwordHash := req.Header.Get("X-Seanime-Token")

		// Allow the following paths to be accessed by anyone
		if path == "/api/v1/status" || // public but restricted
			path == "/events" { // for server events (auth handled by websocket handler)

			if path == "/api/v1/status" {
				// allow status requests by all clients but mark as unauthenticated
				if passwordHash != h.App.ServerPasswordHash() {
					c.Set("unauthenticated", true)
				}
			}

			return next(c)
		}

		if passwordHash == h.App.ServerPasswordHash() {
			h.authFailureRateLimits.reset(authKey)
			return next(c)
		}

		// Garceslab Anime (#100): a playback session's playlists and segments carry that session's
		// own token (bound to the session, the viewer and these paths), not the server's.
		if strings.HasPrefix(path, "/api/v1/playback/hls/") {
			if check := h.playbackLinkCheck.Load(); check != nil && (*check)(c) {
				return next(c)
			}
		}

		// Check HMAC token in query parameter
		token := req.URL.Query().Get("token")
		if token != "" {
			hmacAuth := h.App.GetServerPasswordHMACAuth()
			_, err := hmacAuth.ValidateToken(token, path)
			if err == nil {
				h.authFailureRateLimits.reset(authKey)
				return next(c)
			} else {
				h.App.Logger().Debug().Err(err).Str("path", path).Msg("server auth: HMAC token validation failed")
			}
		}

		// Garceslab Anime: Nakama is parked (internal/parked/nakama), so its peers no longer get
		// their own password check here. The old branch only reached the 501 answer, and it reset
		// the failed-login counter (with an empty host password, on every request), which let a
		// client keep guessing the server password without hitting the limit.

		if !h.authFailureRateLimits.allow(authKey, maxAuthFailuresPerWindow, authFailureWindow) {
			return httpx.StatusError(c, http.StatusTooManyRequests, errTooManyAuthenticationAttempts)
		}

		return httpx.StatusError(c, http.StatusUnauthorized, errors.New("UNAUTHENTICATED"))
	}
}
