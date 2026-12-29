package host

import (
	"net/http"
	"path/filepath"
	"seanime/internal/core"
	"seanime/internal/modules/security"
	"seanime/internal/shared/logging"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/rs/zerolog"
	"github.com/ziflex/lecho/v3"
)

// The route setup of the server (it was internal/handlers' InitRoutesWithModules until refactor
// step S-19 (b) emptied internal/handlers): the server-wide middleware, the event websocket and
// the /api/v1 group with its middleware, then every module's routes.

// routeModules are what the route setup mounts: the modules' routes and middleware.
type routeModules struct {
	// V1 adds the modules' routes (internal/modules/<m>, internal/parked/<x>) to the /api/v1 group,
	// behind its middleware (server password, profiles, features).
	V1 func(v1 *echo.Group)
	// Root adds the modules' routes outside /api (the profile avatar images).
	Root func(e *echo.Echo)
	// Profiles is the profiles module's middleware: it resolves the profile of each request on
	// /events and, right after the server password check, on every /api/v1 route. nil: the
	// server has no profiles (mobile/).
	Profiles echo.MiddlewareFunc
	// Events is the event websocket's handler (the system module's), mounted on /events behind
	// the profiles middleware. nil: no /events route.
	Events echo.HandlerFunc
	// Security is the security module's checks: the server-wide middleware (the trusted local
	// boundary, CORS, the client identity, the server password and features checks). Required.
	Security *security.Guards
}

func initRoutes(app *core.App, e *echo.Echo, mods routeModules) {
	// Garceslab Anime refactor S-06 and S-19 (b): every route is a module's now; they all get the
	// same /api/v1 group with the same middleware (server password, profiles, features).
	profilesMiddleware := mods.Profiles
	if profilesMiddleware == nil {
		profilesMiddleware = func(next echo.HandlerFunc) echo.HandlerFunc { return next }
	}

	// The security module's server-wide middleware (refactor step S-19 (b)), in the same order
	// as before: the trusted local boundary and CORS here, the client identity after the
	// recovery middleware.
	sec := mods.Security
	// #397: a tab id is resumed after a restart only while no websocket of it is open.
	if ws := app.WSEventManager; ws != nil {
		sec.SetConnectedClients(ws.GetClientIds)
	}
	e.Use(sec.TrustedLocalRequestMiddleware)

	// CORS middleware
	e.Use(sec.CORS())

	lechoLogger := lecho.From(*app.Logger)

	urisToSkip := []string{
		"/internal/metrics",
		"/_next",
		"/icons",
		"/events",
		"/api/v1/image-proxy",
		"/api/v1/mediastream/transcode/",
		"/api/v1/torrent-client/list",
		"/api/v1/proxy",
		"/api/v1/directstream/stream",
		// #100: a playback session's playlists and segments, one per few seconds, each with its
		// ?token= (which must stay out of the logs).
		"/api/v1/playback/hls/",
	}

	// Logging middleware
	e.Use(lecho.Middleware(lecho.Config{
		Logger: lechoLogger,
		Skipper: func(c echo.Context) bool {
			if isWebPageRequest(c.Request().Method, c.Request().URL.Path) {
				return true
			}
			path := c.Request().URL.RequestURI()
			if filepath.Ext(c.Request().URL.Path) == ".txt" ||
				filepath.Ext(c.Request().URL.Path) == ".png" ||
				filepath.Ext(c.Request().URL.Path) == ".ico" {
				return true
			}
			for _, uri := range urisToSkip {
				if uri == path || strings.HasPrefix(path, uri) {
					return true
				}
			}
			return false
		},
		Enricher: func(c echo.Context, logger zerolog.Context) zerolog.Context {
			// Add which file the request came from
			return logger.Str("file", c.Path())
		},
		// The request's own fields are written here instead of lecho's, with the secrets of the
		// address hidden: a font's or a subtitle's link carries the stream's ?token= (#100,
		// test-server run: 150 lines with the whole token).
		SkipDefaultFields: true,
		BeforeNext:        func(c echo.Context) { c.Set(requestStartKey, time.Now()) },
		AfterNextEnricher: requestLogFields,
	}))

	// Recovery middleware
	e.Use(middleware.Recover())

	// Client ID middleware
	e.Use(sec.ClientIdentityMiddleware)

	e.Use(headMethodMiddleware)

	if mods.Events != nil {
		e.GET("/events", mods.Events, profilesMiddleware) // profiles-hook: ?profile= on the websocket
	}

	v1 := e.Group("/api").Group("/v1")

	//
	// Auth middleware
	//
	v1.Use(sec.OptionalAuthMiddleware)
	v1.Use(profilesMiddleware) // profiles-hook: resolve the request's profile after the server password check
	v1.Use(sec.FeaturesMiddleware)

	// Every route is a module's (internal/modules/<m>, the parked features' skeletons in
	// internal/parked): refactor step S-19 (b) moved the last routes of internal/handlers into
	// the security, system, settings, catalog, library, playback, debrid and releases modules.

	if mods.V1 != nil {
		mods.V1(v1)
	}
	if mods.Root != nil {
		mods.Root(e)
	}
}

// isWebPageRequest reports whether a request asks for a page of the web interface: a GET or HEAD
// outside /api and /events. The embedded web's static middleware (core.NewEchoApp) runs before
// the request logger: a page that isn't a file (/public/auth, /settings…) goes down the chain,
// the router answers 404, and the static middleware then serves index.html. The logger saw that
// 404 and wrote "ERR status=200 error=code=404" for every page load (#373); pages aren't logged.
func isWebPageRequest(method, path string) bool {
	if method != http.MethodGet && method != http.MethodHead {
		return false
	}
	return path != "/api" && !strings.HasPrefix(path, "/api/") && path != "/events"
}

func headMethodMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		// Skip stream routes
		if strings.Contains(c.Request().URL.Path, "/directstream/stream") ||
			strings.Contains(c.Request().URL.Path, "/nakama") {
			return next(c)
		}

		if c.Request().Method == http.MethodHead {
			// Set the method to GET temporarily to reuse the handler
			c.Request().Method = http.MethodGet

			defer func() {
				c.Request().Method = http.MethodHead
			}() // Restore method after

			// Call the next handler and then clear the response body
			if err := next(c); err != nil {
				if err.Error() == echo.ErrMethodNotAllowed.Error() {
					return c.NoContent(http.StatusOK)
				}

				return err
			}
		}

		return next(c)
	}
}

// requestStartKey is where the request logger keeps when a request began.
const requestStartKey = "garceslab.requestStart"

// requestLogFields are lecho's request fields, with the query secrets of the address and the
// referer hidden (logging.RedactText: token=, k=, api keys…).
func requestLogFields(c echo.Context, logger zerolog.Context) zerolog.Context {
	req, res := c.Request(), c.Response()
	latency := time.Duration(0)
	if start, ok := c.Get(requestStartKey).(time.Time); ok {
		latency = time.Since(start)
	}
	cl := req.Header.Get(echo.HeaderContentLength)
	if cl == "" {
		cl = "0"
	}
	return logger.
		Str("remote_ip", c.RealIP()).
		Str("host", req.Host).
		Str("method", req.Method).
		Str("uri", logging.RedactText(req.RequestURI)).
		Str("user_agent", req.UserAgent()).
		Int("status", res.Status).
		Str("referer", logging.RedactText(req.Referer())).
		Dur("latency", latency).
		Str("latency_human", latency.String()).
		Str("bytes_in", cl).
		Str("bytes_out", strconv.FormatInt(res.Size, 10))
}
