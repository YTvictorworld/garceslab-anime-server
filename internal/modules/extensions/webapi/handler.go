// Package webapi has the extensions module's routes (refactor step S-18b).
package webapi

import (
	"seanime/internal/events"
	"seanime/internal/extension_repo"
	"sync"

	"github.com/labstack/echo/v4"
)

// Ports are what the routes need from the legacy request handling (internal/handlers and
// core.App), set by internal/host.
type Ports struct {
	// PrivilegedExtensionManagementGuard answers 403 and returns an error when the request may not
	// install, change or run extensions (no server password and not a trusted local origin).
	PrivilegedExtensionManagementGuard func(c echo.Context) error
	// ContextClientID returns the client id of the request (what the client identity middleware
	// resolved, or the client id cookie).
	ContextClientID func(c echo.Context) string
	// ManageExtensionsDisabled reports whether the server's "ManageExtensions" feature is off.
	ManageExtensionsDisabled func() bool
}

// Handler serves the extension routes.
type Handler struct {
	repository     *extension_repo.Repository
	wsEventManager events.WSEventManagerInterface
	ports          Ports

	// The pending plugin permission challenges, by challenge id (HandleGrantPluginPermissions).
	grantChallengesMu sync.Mutex
	grantChallenges   map[string]*pluginGrantChallenge
}

// NewHandler returns the handler of the extension routes.
func NewHandler(repository *extension_repo.Repository, wsEventManager events.WSEventManagerInterface, ports Ports) *Handler {
	return &Handler{
		repository:      repository,
		wsEventManager:  wsEventManager,
		ports:           ports,
		grantChallenges: make(map[string]*pluginGrantChallenge),
	}
}

// Routes adds the extension routes, as internal/handlers/routes.go did (the parked extension
// playground adds /extensions/playground/run, internal/parked/extensionplayground).
func (h *Handler) Routes(v1 *echo.Group) {
	v1Extensions := v1.Group("/extensions")
	v1Extensions.POST("/external/fetch", h.HandleFetchExternalExtensionData)
	v1Extensions.POST("/external/install", h.HandleInstallExternalExtension)
	v1Extensions.POST("/external/install-repository", h.HandleInstallExternalExtensionRepository)
	v1Extensions.POST("/external/uninstall", h.HandleUninstallExternalExtension)
	v1Extensions.POST("/external/edit-payload", h.HandleUpdateExtensionCode)
	// Registered twice since Seanime: the second handler (one extension) is the one that answers.
	v1Extensions.POST("/external/reload", h.HandleReloadExternalExtensions)
	v1Extensions.POST("/external/reload", h.HandleReloadExternalExtension)
	v1Extensions.POST("/external/disabled", h.HandleSetExternalExtensionDisabled)
	v1Extensions.POST("/all", h.HandleGetAllExtensions)
	v1Extensions.GET("/updates", h.HandleGetExtensionUpdateData)
	v1Extensions.GET("/list", h.HandleListExtensionData)
	v1Extensions.GET("/payload/:id", h.HandleGetExtensionPayload)
	v1Extensions.GET("/list/development", h.HandleListDevelopmentModeExtensions)
	v1Extensions.GET("/list/manga-provider", h.HandleListMangaProviderExtensions)
	v1Extensions.GET("/list/onlinestream-provider", h.HandleListOnlinestreamProviderExtensions)
	v1Extensions.GET("/list/anime-torrent-provider", h.HandleListAnimeTorrentProviderExtensions)
	v1Extensions.GET("/list/anime-entry-episode-tabs", h.HandleListAnimeEntryEpisodeTabExtensions)
	v1Extensions.GET("/list/custom-source", h.HandleListCustomSourceExtensions)
	v1Extensions.GET("/user-config/:id", h.HandleGetExtensionUserConfig)
	v1Extensions.POST("/user-config", h.HandleSaveExtensionUserConfig)
	v1Extensions.GET("/marketplace", h.HandleGetMarketplaceExtensions)
	v1Extensions.GET("/plugin-settings", h.HandleGetPluginSettings)
	v1Extensions.POST("/plugin-settings/pinned-trays", h.HandleSetPluginSettingsPinnedTrays)
	v1Extensions.POST("/plugin-permissions/grant", h.HandleGrantPluginPermissions)
}
