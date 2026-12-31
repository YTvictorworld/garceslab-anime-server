// Package webapi has the debrid module's routes (refactor step S-19 (b)): the debrid settings,
// the dummy debrid settings and the torrents on the debrid account (add, download, cancel,
// delete, list, info, file previews). They moved here from internal/handlers/debrid.go; their
// paths, answers and file name (the web's endpoint group DEBRID, shared with the playback
// module's debrid stream routes) are the same.
package webapi

import (
	"context"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/modules/system/contracts/features"
	"seanime/internal/torrents/torrent"
	"seanime/internal/util"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// App is what the routes read from the legacy app (core.App) until its parts move into modules;
// internal/host passes an adapter (internal/host/legacyapp).
type App interface {
	Database() *db.Database
	Logger() *zerolog.Logger
	WSEventManager() *events.WSEventManager
	FeatureFlags() features.FeatureFlags
	// InitOrRefreshDebridSettings and InitOrRefreshDummyDebridSettings apply a save;
	// SetDummyDebridSettings replaces the dummy debrid settings in use.
	InitOrRefreshDebridSettings()
	InitOrRefreshDummyDebridSettings()
	SetDummyDebridSettings(s *models.DummyDebridSettings)
	// DebridClientRepository is the playback module's debrid client (nil: none).
	DebridClientRepository() playback.DebridClient
	TorrentRepository() *torrent.Repository
	MetadataProviderRef() *util.Ref[metadata_provider.Provider]
	// EffectiveDebrid returns the debrid settings with the streaming preferences of the profile in
	// ctx; SaveProfileDebridFromBody moves them out of a body to that profile (#101: without a
	// profile they may not change, profiles.ErrProfileRequired).
	EffectiveDebrid(ctx context.Context, global *models.DebridSettings) *models.DebridSettings
	SaveProfileDebridFromBody(ctx context.Context, prev, next *models.DebridSettings) error
}

// Security is what the routes need from the security module's checks. A guard answers the
// request itself (403) and returns an error when it refuses it.
type Security interface {
	GuardStrictLocalOnlyAction(c echo.Context) error
	GuardStrictFilesystemPath(c echo.Context, path string) error
}

// Deps are what the routes need.
type Deps struct {
	App      App
	Security Security
}

// Handler serves the debrid routes.
type Handler struct {
	App      App
	Security Security
}

// NewHandler builds the handler.
func NewHandler(deps Deps) *Handler {
	return &Handler{App: deps.App, Security: deps.Security}
}

// Routes adds the debrid routes to the /api/v1 group, as internal/handlers/routes.go did.
func (h *Handler) Routes(v1 *echo.Group) {
	v1.GET("/debrid/settings", h.HandleGetDebridSettings)
	v1.PATCH("/debrid/settings", h.HandleSaveDebridSettings)
	v1.GET("/debrid/dummy/settings", h.HandleGetDummyDebridSettings)
	v1.PATCH("/debrid/dummy/settings", h.HandleSaveDummyDebridSettings)
	v1.POST("/debrid/torrents", h.HandleDebridAddTorrents)
	v1.POST("/debrid/torrents/download", h.HandleDebridDownloadTorrent)
	v1.POST("/debrid/torrents/cancel", h.HandleDebridCancelDownload)
	v1.DELETE("/debrid/torrent", h.HandleDebridDeleteTorrent)
	v1.GET("/debrid/torrents", h.HandleDebridGetTorrents)
	v1.POST("/debrid/torrents/info", h.HandleDebridGetTorrentInfo)
	v1.POST("/debrid/torrents/file-previews", h.HandleDebridGetTorrentFilePreviews)
	// The debrid stream start and cancel are the playback module's (S-15 (d)), mounted by host.
}
