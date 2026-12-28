// Package webapi is the profiles module's HTTP side: the middleware that resolves the profile of
// every request (this file) and the profile endpoints (profiles*.go), moved here from
// internal/profiles and internal/handlers in refactor step S-12. internal/host passes the
// middleware to the legacy route setup, which runs it on /events and on every /api/v1 route.
package webapi

import (
	"net/http"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/shared/httpx"
	"strings"

	"github.com/labstack/echo/v4"
)

// The contract's names, so this file reads as before the move.
const (
	HeaderName = profiles.HeaderName
	CookieName = profiles.CookieName
	QueryParam = profiles.QueryParam
)

// MiddlewareConfig wires the middleware to the server's client identity.
type MiddlewareConfig struct {
	// ClientID returns the verified client id of the request (required).
	ClientID func(c echo.Context) string
	// Platform returns the client platform (web, denshi, mobile), optional.
	Platform func(c echo.Context) string
	// OnProfile is called for every request with a valid profile (connection tagging).
	OnProfile func(clientID string, profileID int64)
}

// TokenFromRequest returns the profile token from the header, the cookie or (only
// for /events) the query string. On /events the query wins over the cookie: browsers
// send the cookie of the last profile selected in any tab, while ?profile= is the
// profile of the tab that opens the websocket.
func TokenFromRequest(req *http.Request) string {
	if req == nil {
		return ""
	}
	if t := strings.TrimSpace(req.Header.Get(HeaderName)); t != "" {
		return t
	}
	if req.URL != nil && req.URL.Path == "/events" {
		if t := strings.TrimSpace(req.URL.Query().Get(QueryParam)); t != "" {
			return t
		}
	}
	if ck, err := req.Cookie(CookieName); err == nil && strings.TrimSpace(ck.Value) != "" {
		return strings.TrimSpace(ck.Value)
	}
	return ""
}

// Middleware resolves the profile of each request and stores it in the request
// context (profiles.FromContext). It must run after the server password check. When
// enforcement is on, routes that are not public get 401 PROFILE_REQUIRED without a valid
// profile token; the routes that start a server-side playback take the lane (409
// PLAYBACK_BUSY when another profile holds it).
func Middleware(s profiles.Service, lane profiles.PlaybackLane, cfg MiddlewareConfig) echo.MiddlewareFunc {
	reject := func(c echo.Context, err error) error {
		return httpx.StatusError(c, http.StatusUnauthorized, err)
	}
	rejectBusy := func(c echo.Context, err error) error {
		return httpx.StatusError(c, http.StatusConflict, err)
	}
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			req := c.Request()

			if token := TokenFromRequest(req); token != "" && cfg.ClientID != nil {
				clientID := cfg.ClientID(c)
				p, err := s.Resolve(req.Context(), token, clientID)
				if err == nil {
					c.SetRequest(req.WithContext(profiles.WithProfile(req.Context(), p)))
					platform := ""
					if cfg.Platform != nil {
						platform = cfg.Platform(c)
					}
					s.TouchDevice(req.Context(), clientID, p.ID, platform)
					if cfg.OnProfile != nil {
						cfg.OnProfile(clientID, p.ID)
					}
					if err := acquireLaneIfPlayback(lane, c, p, clientID); err != nil {
						return rejectBusy(c, err)
					}
					return next(c)
				}
			}

			// The matched route only (#376 review): the decoded URL path could start with a public
			// prefix while Echo, which routes on the raw path, matched another route.
			if s.Enforced() && !IsPublicRoute(req.Method, routePath(c)) {
				return reject(c, profiles.ErrProfileRequired)
			}
			clientID := ""
			if cfg.ClientID != nil {
				clientID = cfg.ClientID(c)
			}
			if err := acquireLaneIfPlayback(lane, c, nil, clientID); err != nil {
				return rejectBusy(c, err)
			}
			return next(c)
		}
	}
}

// routePath returns the matched route template (e.g. /api/v1/profiles/:id/select),
// or the escaped path as Echo routes it if routing hasn't happened.
func routePath(c echo.Context) string {
	if p := c.Path(); p != "" {
		return p
	}
	return c.Request().URL.EscapedPath()
}

// acquireLaneIfPlayback takes the playback lane for p on the routes that start a
// server-side playback (phase 1: one playback at a time, 409 PLAYBACK_BUSY).
func acquireLaneIfPlayback(lane profiles.PlaybackLane, c echo.Context, p *profiles.Profile, clientID string) error {
	if lane == nil || !IsPlaybackStartRoute(c.Request().Method, routePath(c)) {
		return nil
	}
	return lane.AcquireFor(p, clientID)
}

// IsPlaybackStartRoute reports whether the route starts a server-side playback (it takes the
// lane). Online streaming is played by the client and saves progress with its own requests.
// Phase 2: debrid stream starts and manual tracking take the lane in their handlers instead,
// only when the playback is relayed (a direct debrid stream takes a viewer session).
func IsPlaybackStartRoute(method, route string) bool {
	switch strings.ToUpper(method) + " " + route {
	case "POST /api/v1/playback-manager/play",
		"POST /api/v1/playback-manager/play-random",
		"POST /api/v1/playback-manager/start-playlist",
		"POST /api/v1/playback-manager/playlist-next",
		"POST /api/v1/playback-manager/next-episode",
		"POST /api/v1/playback-manager/autoplay-next-episode",
		"POST /api/v1/directstream/play/localfile",
		"POST /api/v1/torrentstream/start",
		"POST /api/v1/mediastream/request":
		return true
	}
	return false
}
