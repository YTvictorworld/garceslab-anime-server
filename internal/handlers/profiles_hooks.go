package handlers

// Garceslab Anime: the helpers used by the `profiles-hook` lines in upstream handlers (plan
// §3.5, §3.7.3): the websocket's profile tag, the per-profile keys of the package caches, and the
// per-profile settings, theme and torrent auto-select behind the global routes. The profile
// endpoints themselves are the profiles module's (internal/modules/profiles/webapi, refactor step
// S-12). See internal/modules/profiles/HOOKS.md.

import (
	"errors"
	"net/http"
	"seanime/internal/core"
	"seanime/internal/database/db_bridge"
	"seanime/internal/database/models"
	"seanime/internal/modules/catalog/contracts/anime"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/settings"
	"strings"

	"github.com/labstack/echo/v4"
)

// tagWebsocketProfile tags a new /events connection with the profile of its
// ?profile= token (plan §3.7.1).
func (h *Handler) tagWebsocketProfile(c echo.Context, connID string) {
	if !h.profilesRuntimeOn() {
		return
	}
	if p := profiles.FromContext(c.Request().Context()); p != nil {
		h.App.ProfilesRuntime.Tags.Tag(connID, p.ID)
	}
}

// requestProfileID is the profile of the request (0 without one). Used as the key of
// the per-profile package caches.
func requestProfileID(c echo.Context) int64 {
	return profiles.IDFromContext(c.Request().Context())
}

func (h *Handler) profilesRuntimeOn() bool {
	return h.App != nil && h.App.ProfilesRuntime != nil
}

func (h *Handler) respondProfileSettingsError(c echo.Context, err error) error {
	if errors.Is(err, settings.ErrInvalidSetting) {
		return h.RespondWithStatusError(c, http.StatusBadRequest, err)
	}
	return h.RespondWithError(c, err)
}

//----------------------------------------------------------------------------------------------------------------------
// Settings (hooks in settings.go)

// saveProfileSettingsFromBody moves the per-profile fields of a full settings body
// to the request's profile and restores their global values in the body.
func (h *Handler) saveProfileSettingsFromBody(c echo.Context, prev *models.Settings, lib *models.LibrarySettings, al *models.AnilistSettings) error {
	if !h.profilesRuntimeOn() {
		return nil
	}
	pid := requestProfileID(c)
	if pid <= 0 {
		return nil
	}
	ctx := c.Request().Context()
	store := h.App.ProfilesRuntime.Settings
	current, err := store.Get(ctx, pid)
	if err != nil {
		return err
	}
	next := store.Split(prev, &models.Settings{Library: lib, Anilist: al}, current)
	return store.Save(ctx, pid, next)
}

// patchProfileSetting handles PATCH /settings/path for per-profile fields.
func (h *Handler) patchProfileSetting(c echo.Context, path string, value any) (bool, error) {
	if !h.profilesRuntimeOn() || !settings.IsProfileField(path) {
		return false, nil
	}
	pid := requestProfileID(c)
	if pid <= 0 {
		return false, nil
	}
	ctx := c.Request().Context()
	store := h.App.ProfilesRuntime.Settings
	current, err := store.Get(ctx, pid)
	if err != nil {
		return true, h.RespondWithError(c, err)
	}
	if err := current.SetPath(path, value); err != nil {
		return true, h.respondProfileSettingsError(c, err)
	}
	if err := store.Save(ctx, pid, current); err != nil {
		return true, h.respondProfileSettingsError(c, err)
	}
	// No module refresh: the per-profile values are read when they are used.
	return true, h.RespondWithData(c, h.NewStatus(c))
}

//----------------------------------------------------------------------------------------------------------------------
// Theme (hooks in theme.go and status.go)

func (h *Handler) profileTheme(c echo.Context) (*models.Theme, bool) {
	if !h.profilesRuntimeOn() {
		return nil, false
	}
	pid := requestProfileID(c)
	if pid <= 0 {
		return nil, false
	}
	t, found, err := h.App.ProfilesRuntime.Settings.Theme(c.Request().Context(), pid)
	if err != nil || !found {
		return nil, false
	}
	return t, true
}

func (h *Handler) saveProfileTheme(c echo.Context, t *models.Theme) (bool, error) {
	if !h.profilesRuntimeOn() {
		return false, nil
	}
	pid := requestProfileID(c)
	if pid <= 0 {
		return false, nil
	}
	if cur, ok := h.profileTheme(c); ok && t.HomeItems == nil {
		t.HomeItems = cur.HomeItems
	}
	t.ID = 1
	if err := h.App.ProfilesRuntime.Settings.SaveTheme(c.Request().Context(), pid, t); err != nil {
		return true, h.RespondWithError(c, err)
	}
	return true, h.RespondWithData(c, t)
}

//----------------------------------------------------------------------------------------------------------------------
// Torrent auto-select (hooks in torrent_search.go)

func (h *Handler) profileAutoSelect(c echo.Context) (bool, *anime.AutoSelectProfile, error) {
	if !h.profilesRuntimeOn() {
		return false, nil, nil
	}
	if pid := requestProfileID(c); pid > 0 {
		p, found, err := h.App.ProfilesRuntime.Settings.AutoSelect(c.Request().Context(), pid)
		if err != nil {
			return true, nil, err
		}
		if found {
			return true, p, nil
		}
	}
	// No profile auto-select: the global one (never the playing profile's).
	p, err := db_bridge.GetGlobalAutoSelectProfile(h.App.Database)
	return true, p, err
}

func (h *Handler) saveProfileAutoSelect(c echo.Context, p *anime.AutoSelectProfile) (bool, *anime.AutoSelectProfile, error) {
	pid := requestProfileID(c)
	if !h.profilesRuntimeOn() || pid <= 0 {
		return false, nil, nil
	}
	if err := h.App.ProfilesRuntime.Settings.SaveAutoSelect(c.Request().Context(), pid, p); err != nil {
		return true, nil, err
	}
	saved, _, err := h.App.ProfilesRuntime.Settings.AutoSelect(c.Request().Context(), pid)
	return true, saved, err
}

func (h *Handler) deleteProfileAutoSelect(c echo.Context) (bool, error) {
	pid := requestProfileID(c)
	if !h.profilesRuntimeOn() || pid <= 0 {
		return false, nil
	}
	return true, h.App.ProfilesRuntime.Settings.DeleteAutoSelect(c.Request().Context(), pid)
}

// RequestClientID returns the client id resolved by the client identity middleware (signed
// header, trusted claimed header, or the HttpOnly cookie). internal/host passes it to the
// profiles module.
func RequestClientID(c echo.Context) string {
	id, _ := c.Get(clientIdCookieName).(string)
	return strings.TrimSpace(id)
}

// MediaConsumptionGuard is the check of the routes that serve media, for the modules' routes
// (the playback module's direct stream routes, refactor step S-15 (d)): it answers 403 and
// returns an error when the request may not consume media.
func MediaConsumptionGuard(app *core.App) func(c echo.Context) error {
	h := &Handler{App: app}
	return h.guardMediaConsumption
}

// MediaConsumptionDenied returns the 403 error for a request that may not consume media (nil if
// it may), without answering: the direct stream's byte handler writes it as plain text.
func MediaConsumptionDenied(app *core.App) func(r *http.Request) error {
	return func(r *http.Request) error {
		if app != nil && app.Config != nil && !canConsumeMedia(r, app.Config.Server.Password, app.Config.Server.AccessAllowlist) {
			return errPrivilegedExecutionDenied
		}
		return nil
	}
}

// StrictFilesystemPathGuard is the strict mode's check of a filesystem path, for the modules'
// routes: it answers 403 and returns an error for a path the strict mode refuses.
func StrictFilesystemPathGuard(app *core.App) func(c echo.Context, path string) error {
	h := &Handler{App: app}
	return h.guardStrictFilesystemPath
}

// RequestClientPlatform returns the client platform set by the client identity middleware.
func RequestClientPlatform(c echo.Context) string { return requestPlatform(c) }

// RequestUsesTrustedHTTPS reports whether the request reached the server over trusted HTTPS
// (the Secure flag of the cookies).
func RequestUsesTrustedHTTPS(r *http.Request) bool { return requestUsesTrustedHTTPS(r) }

// fillProfilesStatus adds the profiles block and the current profile to /status.
func (h *Handler) fillProfilesStatus(c echo.Context, status *Status) {
	if h.App == nil || h.App.Profiles == nil || status == nil {
		return
	}
	st := h.App.Profiles.Status(c.Request().Context())
	status.Profiles = &st
	status.CurrentProfile = profiles.FromContext(c.Request().Context())

	if h.App.ProfilesRuntime == nil {
		return
	}
	// The server's AniList account is never exposed: the user is the profile.
	status.User = core.ProfileUser(status.CurrentProfile)
	if status.Settings != nil {
		status.Settings = h.App.EffectiveSettings(c.Request().Context(), status.Settings)
	}
	if t, ok := h.profileTheme(c); ok {
		cp := *t
		cp.HomeItems = nil
		status.ThemeSettings = &cp
	}
}
