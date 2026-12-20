// Package webapi has the settings module's routes (refactor step S-19 (b)): the app settings
// (read, save, change one field, the first setup, the media player and auto-downloader sections)
// and the theme. They moved here from internal/handlers; their paths, answers and file names
// (the web's endpoint groups) are the same.
package webapi

import (
	"context"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// App is what the routes read from the legacy app (core.App) until its parts move into modules;
// internal/host passes an adapter (internal/host/legacyapp).
type App interface {
	Database() *db.Database
	Logger() *zerolog.Logger
	WSEventManager() *events.WSEventManager
	// EffectiveSettings returns global with the overrides of the profile in ctx.
	EffectiveSettings(ctx context.Context, global *models.Settings) *models.Settings
	// InitOrRefreshModules applies saved settings to the app's parts.
	InitOrRefreshModules()
	// RunInBackground runs fn in the app's tracked background work, which stopping the server
	// waits for.
	RunInBackground(name string, fn func(ctx context.Context))
}

// Security is what the routes need from the security module's checks. A guard answers the
// request itself (403) and returns an error when it refuses it.
type Security interface {
	GuardStrictSettingsMutation(c echo.Context, prev *models.Settings, nextLibrary *models.LibrarySettings, nextManga *models.MangaSettings) error
	GuardPrivilegedSettingsMutation(c echo.Context, prev *models.Settings, nextMedia *models.MediaPlayerSettings, nextTorrent *models.TorrentSettings) error
}

// ProfileHooks are the per-profile parts of the settings and theme routes (the profiles module's
// hooks): a profile's own settings fields and theme.
type ProfileHooks interface {
	// SaveProfileSettingsFromBody moves the per-profile fields of a full settings body to the
	// request's profile and restores their global values in the body.
	SaveProfileSettingsFromBody(c echo.Context, prev *models.Settings, lib *models.LibrarySettings, al *models.AnilistSettings) error
	// PatchProfileSetting changes one per-profile field and answers (false: not a profile field
	// or no profile, the global settings change).
	PatchProfileSetting(c echo.Context, path string, value any) (bool, error)
	// RespondProfileSettingsError answers an error of a profile's settings (400 for an invalid
	// value).
	RespondProfileSettingsError(c echo.Context, err error) error
	ProfileTheme(c echo.Context) (*models.Theme, bool)
	SaveProfileTheme(c echo.Context, t *models.Theme) (bool, error)
}

// Deps are what the routes need.
type Deps struct {
	App      App
	Security Security
	Profiles ProfileHooks
	// Status builds the server status of a request (the system module's), which a settings save
	// answers with.
	Status func(c echo.Context) any
}

// Handler serves the settings and theme routes.
type Handler struct {
	App      App
	Security Security
	Profiles ProfileHooks
	status   func(c echo.Context) any
}

// NewHandler builds the handler.
func NewHandler(deps Deps) *Handler {
	return &Handler{App: deps.App, Security: deps.Security, Profiles: deps.Profiles, status: deps.Status}
}

// Routes adds the settings and theme routes to the /api/v1 group, as internal/handlers/routes.go
// did.
func (h *Handler) Routes(v1 *echo.Group) {
	v1.GET("/settings", h.HandleGetSettings)
	v1.PATCH("/settings", h.HandleSaveSettings)
	v1.PATCH("/settings/path", h.HandlePatchSetting)
	v1.POST("/start", h.HandleGettingStarted)
	v1.PATCH("/settings/auto-downloader", h.HandleSaveAutoDownloaderSettings)
	v1.PATCH("/settings/media-player", h.HandleSaveMediaPlayerSettings)
	// The auto-downloader is parked: internal/parked/autodownloader mounts its routes (501).
	// PATCH /settings/auto-downloader above still saves its settings.

	v1.GET("/theme", h.HandleGetTheme)
	v1.PATCH("/theme", h.HandleUpdateTheme)
}

// NewStatus returns the server status of the request (nil before the status is set).
func (h *Handler) NewStatus(c echo.Context) any {
	if h.status == nil {
		return nil
	}
	return h.status(c)
}
