// Package webapi has the security module's request checks (refactor step S-19 (b)): the server
// password check and its failed-login limit, the features check, the client identity, the trusted
// local origin and strict mode boundaries, the privileged settings guards, and the AniList login
// and logout routes. They moved here from internal/handlers; the routes' paths, answers and file
// names (the web's endpoint groups) are the same, and the middleware runs in the same order.
package webapi

import (
	"seanime/internal/database/models"
	"seanime/internal/modules/system/contracts/features"
	"seanime/internal/util"
	"sync/atomic"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// App is what the checks read from the legacy app (core.App) until its parts move into modules;
// internal/host passes an adapter (internal/host/legacyapp).
type App interface {
	Logger() *zerolog.Logger
	// HasConfig reports whether the app has a configuration (tests may leave it out; the checks
	// that need one let the request through without it, as before).
	HasConfig() bool
	// ServerPassword is the server password ("" for none), ServerPasswordHash what the clients
	// send, ServerAccessAllowlist the extra hosts and origins allowed.
	ServerPassword() string
	ServerPasswordHash() string
	ServerAccessAllowlist() []string
	// GetServerPasswordHMACAuth signs the stream URLs' tokens; GetClientIdentityHMACAuth the
	// client ids.
	GetServerPasswordHMACAuth() *util.HMACAuth
	GetClientIdentityHMACAuth() *util.HMACAuth
	FeatureManager() *features.FeatureManager
	// The settings in use (strict mode's allowed folders).
	Settings() *models.Settings
	MediastreamSettings() *models.MediastreamSettings
	TorrentstreamSettings() *models.TorrentstreamSettings
	// The AniList account (the login and logout routes).
	HasProfilesRuntime() bool
	LoginToAnilist(token string) error
	LogoutFromAnilist()
}

// Deps are what the module needs.
type Deps struct {
	App App
	// Status builds the server status of a request (the system module's), which the login and
	// logout answer with.
	Status func(c echo.Context) any
}

// Handler is the security checks and the login routes.
type Handler struct {
	App    App
	status func(c echo.Context) any

	// The failed logins (the server password check and the websocket's token) and the websocket
	// upgrades, per client address (abuse_limits.go).
	authFailureRateLimits      *rateLimitStore
	websocketUpgradeRateLimits *rateLimitStore

	// playbackLinkCheck lets a playback session's playlist or segment request through the
	// password check when it carries that session's own token (#100; nil: none).
	playbackLinkCheck atomic.Pointer[func(c echo.Context) bool]

	// Garceslab Anime (#397): when this server started, the clock, and the clients with an open
	// websocket (nil: unknown), for the tab ids resumed after a restart (client_tab_identity.go).
	startedAt        time.Time
	now              func() time.Time
	connectedClients atomic.Pointer[func() []string]
}

// SetConnectedClients sets how the clients with an open websocket are listed (the websocket event
// manager's). Without it no tab id is resumed without its proof after a restart.
func (h *Handler) SetConnectedClients(list func() []string) {
	if list == nil {
		h.connectedClients.Store(nil)
		return
	}
	h.connectedClients.Store(&list)
}

// SetPlaybackLinkCheck sets how a playback session's link is checked (the playback module's).
func (h *Handler) SetPlaybackLinkCheck(check func(c echo.Context) bool) {
	if check == nil {
		h.playbackLinkCheck.Store(nil)
		return
	}
	h.playbackLinkCheck.Store(&check)
}

// NewHandler builds the handler.
func NewHandler(deps Deps) *Handler {
	return &Handler{
		App:                        deps.App,
		status:                     deps.Status,
		authFailureRateLimits:      newRateLimitStore(),
		websocketUpgradeRateLimits: newRateLimitStore(),
		startedAt:                  time.Now(),
		now:                        time.Now,
	}
}

// Routes adds the login routes to the /api/v1 group, as internal/handlers/routes.go did.
func (h *Handler) Routes(v1 *echo.Group) {
	v1.POST("/auth/login", h.HandleLogin)
	v1.POST("/auth/logout", h.HandleLogout)
}

// NewStatus returns the server status of the request (nil before the status is set).
func (h *Handler) NewStatus(c echo.Context) any {
	if h.status == nil {
		return nil
	}
	return h.status(c)
}
