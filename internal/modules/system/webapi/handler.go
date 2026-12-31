// Package webapi has the system module's routes (refactor step S-19 (b)): the server status, the
// logs and the memory profiles, the app updates and announcements (with the update downloads and
// the torrent file download of download.go), the API docs, the video proxy and the event websocket
// (/events). They moved here from internal/handlers; their paths, answers
// and file names (the web's endpoint groups) are the same.
package webapi

import (
	"context"
	"net/http"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"
	"seanime/internal/modules/system/contracts/features"
	"seanime/internal/updater"
	"seanime/internal/user"
	"seanime/internal/util"
	proxies "seanime/internal/util/proxies"
	"seanime/internal/util/result"
	"sync"
	"sync/atomic"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// App is what the routes read from the legacy app (core.App) until its parts move into modules;
// internal/host passes an adapter (internal/host/legacyapp).
type App interface {
	Database() *db.Database
	Logger() *zerolog.Logger
	WSEventManager() *events.WSEventManager
	Updater() *updater.Updater
	SelfUpdater() *updater.SelfUpdater
	// Settings is the app settings in use; MediastreamSettings, TorrentstreamSettings and
	// DebridSettings the other settings in use (each nil until loaded).
	Settings() *models.Settings
	MediastreamSettings() *models.MediastreamSettings
	TorrentstreamSettings() *models.TorrentstreamSettings
	DebridSettings() *models.DebridSettings
	GetUsername() string
	Version() string
	ServerReady() bool
	IsDesktopSidecar() bool
	ShowTour() string
	FeatureFlags() features.FeatureFlags
	FeatureManager() *features.FeatureManager
	// OnFlushLogs writes the buffered logs to the log file (nil: nothing to flush).
	OnFlushLogs() func()
	// The configuration ("" or false without one).
	ServerPassword() string
	ServerOffline() bool
	AppDataDir() string
	LogsDir() string
	AnilistClientID() string
	// The profiles (the status's profiles block) and the viewer sessions (the websocket's side).
	Profiles() profiles.Service
	HasProfilesRuntime() bool
	ProfileUser(p *profiles.Profile) *user.User
	EffectiveSettings(ctx context.Context, global *models.Settings) *models.Settings
	// EffectiveDebrid and EffectiveTorrentstream return the settings with the streaming
	// preferences of the profile in ctx (#101).
	EffectiveDebrid(ctx context.Context, global *models.DebridSettings) *models.DebridSettings
	EffectiveTorrentstream(ctx context.Context, global *models.TorrentstreamSettings) *models.TorrentstreamSettings
	ViewerSessions() sessions.Registry
}

// Security is what the routes need from the security module's request checks. A guard answers
// the request itself (403, 401 or 429) and returns an error when it refuses it.
type Security interface {
	// GuardStrictLocalOnlyAction refuses a request that isn't from this machine in strict mode.
	GuardStrictLocalOnlyAction(c echo.Context) error
	// GuardStrictFilesystemPath refuses, in strict mode, a folder outside the allowed roots.
	GuardStrictFilesystemPath(c echo.Context, path string) error
	// GuardPrivilegedLocalExecution refuses a request that may not run programs on this machine.
	GuardPrivilegedLocalExecution(c echo.Context) error
	// IsStrictModeSensitive reports whether the status must leave out the private parts.
	IsStrictModeSensitive(r *http.Request) bool
	// GuardWebsocket runs the websocket's checks (the upgrade and failed-login rate limits, the
	// server password, the page's origin); handled is true when it answered the request.
	GuardWebsocket(c echo.Context) (handled bool, err error)
	// WebsocketOriginPermitted is the websocket upgrade's origin check.
	WebsocketOriginPermitted(r *http.Request) bool
	// ContextClientID and ContextClientPlatform are the request's client id and platform (what
	// the client identity middleware resolved); ClientIdentityProof signs a client id.
	ContextClientID(c echo.Context) string
	ContextClientPlatform(c echo.Context) string
	ClientIdentityProof(clientID string) string
}

// ProfileHooks are the per-profile parts of the global routes (the profiles module's hooks).
type ProfileHooks interface {
	// TagWebsocketProfile routes the events of the request's profile to a new websocket.
	TagWebsocketProfile(c echo.Context, connID string)
	// ProfileTheme is the request's profile's theme (false: the global one applies).
	ProfileTheme(c echo.Context) (*models.Theme, bool)
	// SaveProfileTheme saves the theme for the request's profile and answers (false: none, the
	// global theme is saved).
	SaveProfileTheme(c echo.Context, t *models.Theme) (bool, error)
}

// Deps are what the routes need.
type Deps struct {
	App      App
	Security Security
	Profiles ProfileHooks
	// ClientEvents handles the events the clients send over the websocket (the plugins' and web
	// views' events).
	ClientEvents func(event *events.WebsocketClientEvent)
}

// Handler serves the system routes.
type Handler struct {
	App          App
	Security     Security
	Profiles     ProfileHooks
	clientEvents func(event *events.WebsocketClientEvent)

	// clientInfoCache is the device and platform of each user agent (the status).
	clientInfoCache *result.Map[string, util.ClientInfo]
	// newestLogFilename is the newest server log (it can't be deleted). Listing the logs writes
	// it while deleting logs reads it, from concurrent requests.
	newestLogFilename atomic.Pointer[string]
	// changelogCache is the changelog, by version range.
	changelogCache *result.Cache[string, []*changelogItem]
	// cachedDocs are the grouped API docs, downloaded once (concurrent requests read and write
	// it).
	cachedDocs atomic.Pointer[[]*ApiDocsGroup]
	// videoProxy is the video proxy's HTTP clients.
	videoProxy *videoProxy
	// downloadGrantChallenges are the pending verification codes of the torrent file downloads,
	// by challenge id.
	downloadGrantChallengesMu sync.Mutex
	downloadGrantChallenges   map[string]*downloadGrantChallenge

	// beforeWebsocketUpgradeHook runs after a websocket connection is registered, before the
	// upgrade; afterWebsocketUpgradeHook right after the upgrade, before the connection starts
	// sending. Tests only.
	beforeWebsocketUpgradeHook func(clientID string)
	afterWebsocketUpgradeHook  func(clientID string)
}

// NewHandler builds the handler.
func NewHandler(deps Deps) *Handler {
	return &Handler{
		App:                     deps.App,
		Security:                deps.Security,
		Profiles:                deps.Profiles,
		clientEvents:            deps.ClientEvents,
		clientInfoCache:         result.NewMap[string, util.ClientInfo](),
		changelogCache:          result.NewCache[string, []*changelogItem](),
		videoProxy:              newVideoProxy(),
		downloadGrantChallenges: make(map[string]*downloadGrantChallenge),
	}
}

// Routes adds the system routes to the /api/v1 group, as internal/handlers/routes.go did.
func (h *Handler) Routes(v1 *echo.Group) {
	// The image proxy (internal/util/proxies; its route was the route setup's own until refactor
	// step S-19 (b)).
	imageProxy := &proxies.ImageProxy{}
	v1.GET("/image-proxy", imageProxy.ProxyImage)

	v1.GET("/internal/docs", h.HandleGetDocs)

	v1.GET("/proxy", h.VideoProxy)
	v1.HEAD("/proxy", h.VideoProxy)

	v1.GET("/status", h.HandleGetStatus)

	v1.GET("/status/home-items", h.HandleGetHomeItems)
	v1.POST("/status/home-items", h.HandleUpdateHomeItems)

	v1.GET("/log/*", h.HandleGetLogContent)
	v1.GET("/logs/filenames", h.HandleGetLogFilenames)
	v1.DELETE("/logs", h.HandleDeleteLogs)
	v1.GET("/logs/latest", h.HandleGetLatestLogContent)

	v1.GET("/memory/stats", h.HandleGetMemoryStats)
	v1.GET("/memory/profile", h.HandleGetMemoryProfile)
	v1.GET("/memory/goroutine", h.HandleGetGoRoutineProfile)
	v1.GET("/memory/cpu", h.HandleGetCPUProfile)
	v1.POST("/memory/gc", h.HandleForceGC)

	v1.POST("/announcements", h.HandleGetAnnouncements)

	// Updates
	v1.GET("/latest-update", h.HandleGetLatestUpdate)
	v1.GET("/changelog", h.HandleGetChangelog)
	v1.POST("/install-update", h.HandleInstallLatestUpdate)
	v1.POST("/download-release", h.HandleDownloadRelease)
	v1.POST("/download-mac-denshi-update", h.HandleDownloadMacDenshiUpdate)
	v1.POST("/check-for-updates", h.HandleCheckForUpdates)

	// Download
	v1.POST("/download-torrent-file", h.HandleDownloadTorrentFile)
}

// Events is the handler of the event websocket (/events), which internal/host mounts outside
// /api/v1 with the profiles middleware.
func (h *Handler) Events(c echo.Context) error { return h.webSocketEventHandler(c) }

// Status returns the server status of the request (what GET /status answers), for the other
// modules' routes that answer with it (the login, a settings save).
func (h *Handler) Status(c echo.Context) any { return h.NewStatus(c) }

// handleClientEvent passes an event a client sent over the websocket on (internal/handlers'
// events_webview.go did, through the websocket event manager).
func (h *Handler) handleClientEvent(event *events.WebsocketClientEvent) {
	if h.clientEvents != nil {
		h.clientEvents(event)
	}
}
