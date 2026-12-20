package handlers

// Refactor step S-19 (b): the bridges between the modules' routes and the legacy handlers that
// haven't moved yet. internal/host passes them as the modules' ports, and passes the legacy
// handlers what they need from the modules (ModuleRoutes); each one goes away when the code it
// calls moves into its module.

import (
	"net/http"
	"seanime/internal/core"
	"seanime/internal/database/models"

	"github.com/labstack/echo/v4"
)

// Security is what the legacy handlers and the route setup use of the security module (its
// server-wide middleware and its checks); internal/host passes the module's checks
// (ModuleRoutes.Security).
type Security interface {
	// The server-wide middleware, in the order the route setup uses them.
	TrustedLocalRequestMiddleware(next echo.HandlerFunc) echo.HandlerFunc
	CORS() echo.MiddlewareFunc
	ClientIdentityMiddleware(next echo.HandlerFunc) echo.HandlerFunc
	OptionalAuthMiddleware(next echo.HandlerFunc) echo.HandlerFunc
	FeaturesMiddleware(next echo.HandlerFunc) echo.HandlerFunc

	// The checks of the legacy routes.
	GuardStrictLocalOnlyAction(c echo.Context) error
	GuardStrictFilesystemPath(c echo.Context, path string) error
	GuardStrictSettingsMutation(c echo.Context, prev *models.Settings, nextLibrary *models.LibrarySettings, nextManga *models.MangaSettings) error
	GuardStrictMediastreamRootMutation(c echo.Context, prev *models.MediastreamSettings, next *models.MediastreamSettings) error
	GuardStrictTorrentstreamRootMutation(c echo.Context, prev *models.TorrentstreamSettings, next *models.TorrentstreamSettings) error
	GuardPrivilegedSettingsMutation(c echo.Context, prev *models.Settings, nextMedia *models.MediaPlayerSettings, nextTorrent *models.TorrentSettings) error
	GuardPrivilegedMediastreamSettingsMutation(c echo.Context, prev *models.MediastreamSettings, next *models.MediastreamSettings) error
	GuardPrivilegedMediastream(c echo.Context, settings *models.MediastreamSettings) error
	GuardPrivilegedLocalExecution(c echo.Context) error
	GuardMediaConsumption(c echo.Context) error
	CanConsumeMedia(r *http.Request) bool
	RequestClientIDOr(c echo.Context, claimed string) string
}

// The legacy handlers' names for the security module's checks.

func (h *Handler) guardStrictLocalOnlyAction(c echo.Context) error {
	return h.security.GuardStrictLocalOnlyAction(c)
}

func (h *Handler) guardStrictFilesystemPath(c echo.Context, path string) error {
	return h.security.GuardStrictFilesystemPath(c, path)
}

func (h *Handler) guardStrictSettingsMutation(c echo.Context, prev *models.Settings, nextLibrary *models.LibrarySettings, nextManga *models.MangaSettings) error {
	return h.security.GuardStrictSettingsMutation(c, prev, nextLibrary, nextManga)
}

func (h *Handler) guardStrictMediastreamRootMutation(c echo.Context, prev *models.MediastreamSettings, next *models.MediastreamSettings) error {
	return h.security.GuardStrictMediastreamRootMutation(c, prev, next)
}

func (h *Handler) guardStrictTorrentstreamRootMutation(c echo.Context, prev *models.TorrentstreamSettings, next *models.TorrentstreamSettings) error {
	return h.security.GuardStrictTorrentstreamRootMutation(c, prev, next)
}

func (h *Handler) guardPrivilegedSettingsMutation(c echo.Context, prev *models.Settings, nextMedia *models.MediaPlayerSettings, nextTorrent *models.TorrentSettings) error {
	return h.security.GuardPrivilegedSettingsMutation(c, prev, nextMedia, nextTorrent)
}

func (h *Handler) guardPrivilegedMediastreamSettingsMutation(c echo.Context, prev *models.MediastreamSettings, next *models.MediastreamSettings) error {
	return h.security.GuardPrivilegedMediastreamSettingsMutation(c, prev, next)
}

func (h *Handler) guardPrivilegedMediastream(c echo.Context, settings *models.MediastreamSettings) error {
	return h.security.GuardPrivilegedMediastream(c, settings)
}

func (h *Handler) guardPrivilegedLocalExecution(c echo.Context) error {
	return h.security.GuardPrivilegedLocalExecution(c)
}

func (h *Handler) guardMediaConsumption(c echo.Context) error {
	return h.security.GuardMediaConsumption(c)
}

func (h *Handler) getRequestClientId(c echo.Context, claimed string) string {
	return h.security.RequestClientIDOr(c, claimed)
}

// LegacyProfileHooks is the per-profile parts of the global routes (profiles_hooks.go) as the
// modules' routes ask for them.
type LegacyProfileHooks struct {
	h *Handler
}

// NewLegacyProfileHooks returns the profile hooks of app; status builds the server status a
// per-profile settings change answers with (the system module's).
func NewLegacyProfileHooks(app *core.App, status func(c echo.Context) any) *LegacyProfileHooks {
	return &LegacyProfileHooks{h: &Handler{App: app, status: status}}
}

// TagWebsocketProfile routes the events of the request's profile to a new websocket.
func (p *LegacyProfileHooks) TagWebsocketProfile(c echo.Context, connID string) {
	p.h.tagWebsocketProfile(c, connID)
}

// ProfileTheme is the request's profile's theme (false: the global one applies).
func (p *LegacyProfileHooks) ProfileTheme(c echo.Context) (*models.Theme, bool) {
	return p.h.profileTheme(c)
}

// SaveProfileTheme saves the theme for the request's profile and answers (false: none).
func (p *LegacyProfileHooks) SaveProfileTheme(c echo.Context, t *models.Theme) (bool, error) {
	return p.h.saveProfileTheme(c, t)
}

// SaveProfileSettingsFromBody moves the per-profile fields of a full settings body to the
// request's profile and restores their global values in the body.
func (p *LegacyProfileHooks) SaveProfileSettingsFromBody(c echo.Context, prev *models.Settings, lib *models.LibrarySettings, al *models.AnilistSettings) error {
	return p.h.saveProfileSettingsFromBody(c, prev, lib, al)
}

// PatchProfileSetting changes one per-profile field and answers (false: not a profile field or
// no profile).
func (p *LegacyProfileHooks) PatchProfileSetting(c echo.Context, path string, value any) (bool, error) {
	return p.h.patchProfileSetting(c, path, value)
}

// RespondProfileSettingsError answers an error of a profile's settings (400 for an invalid value).
func (p *LegacyProfileHooks) RespondProfileSettingsError(c echo.Context, err error) error {
	return p.h.respondProfileSettingsError(c, err)
}

// NewStatus returns the server status of the request, which the system module builds since
// refactor step S-19 (b) (nil before the routes are mounted with it).
func (h *Handler) NewStatus(c echo.Context) any {
	if h.status == nil {
		return nil
	}
	return h.status(c)
}
