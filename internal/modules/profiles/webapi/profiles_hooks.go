package webapi

// Garceslab Anime: the helpers used by the `profiles-hook` lines in upstream handlers (plan
// §3.5, §3.7.3): the websocket's profile tag, the per-profile keys of the package caches, and the
// per-profile settings, theme and torrent auto-select behind the global routes. The profile
// endpoints themselves are the profiles module's (internal/modules/profiles/webapi, refactor step
// S-12). See internal/modules/profiles/HOOKS.md. Refactor step S-19 (b) moved these helpers here
// from internal/handlers: the other modules' routes call them through their ProfileHooks ports.

import (
	"errors"
	"net/http"
	"seanime/internal/database/db_bridge"
	"seanime/internal/database/models"
	"seanime/internal/modules/catalog/contracts/anime"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/shared/httpx"

	"github.com/labstack/echo/v4"
)

// TagWebsocketProfile tags a new /events connection with the profile of its
// ?profile= token (plan §3.7.1).
func (h *Hooks) TagWebsocketProfile(c echo.Context, connID string) {
	if !h.profilesRuntimeOn() {
		return
	}
	if p := profiles.FromContext(c.Request().Context()); p != nil {
		h.tags.Tag(connID, p.ID)
	}
}

// requestProfileID is the profile of the request (0 without one). Used as the key of
// the per-profile package caches.
func requestProfileID(c echo.Context) int64 {
	return profiles.IDFromContext(c.Request().Context())
}

func (h *Hooks) profilesRuntimeOn() bool {
	return h != nil && h.App != nil && h.App.HasProfilesRuntime()
}

func (h *Hooks) RespondProfileSettingsError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, settings.ErrInvalidSetting):
		return httpx.StatusError(c, http.StatusBadRequest, err)
	case errors.Is(err, profiles.ErrProfileRequired):
		// #101: a viewer setting can only change for a profile, never globally. 403, not 401:
		// the web treats 401 as "server password needed".
		return httpx.StatusError(c, http.StatusForbidden, err)
	}
	return httpx.Error(c, err)
}

//----------------------------------------------------------------------------------------------------------------------
// Settings (hooks in settings.go)

// SaveProfileSettingsFromBody moves the per-profile fields of a full settings body
// to the request's profile and restores their global values in the body. Without a profile
// they may not change (#101: profiles.ErrProfileRequired, answered 403 by
// RespondProfileSettingsError).
func (h *Hooks) SaveProfileSettingsFromBody(c echo.Context, prev *models.Settings, lib *models.LibrarySettings, al *models.AnilistSettings) error {
	if !h.profilesRuntimeOn() {
		return nil
	}
	return h.settings.ApplySettingsBody(c.Request().Context(), requestProfileID(c), prev, &models.Settings{Library: lib, Anilist: al})
}

// PatchProfileSetting handles PATCH /settings/path for per-profile fields. Without a profile
// such a field isn't written to the global settings either (#101: 403 PROFILE_REQUIRED).
func (h *Hooks) PatchProfileSetting(c echo.Context, path string, value any) (bool, error) {
	if !h.profilesRuntimeOn() || !settings.IsProfileField(path) {
		return false, nil
	}
	pid := requestProfileID(c)
	if pid <= 0 {
		return true, h.RespondProfileSettingsError(c, profiles.ErrProfileRequired)
	}
	_, err := h.settings.Update(c.Request().Context(), pid, func(cur *settings.ProfileSettings) error {
		return cur.SetPath(path, value)
	})
	if err != nil {
		return true, h.RespondProfileSettingsError(c, err)
	}
	// No module refresh: the per-profile values are read when they are used.
	return true, httpx.Data(c, h.status(c))
}

//----------------------------------------------------------------------------------------------------------------------
// Theme (hooks in theme.go and status.go)

func (h *Hooks) ProfileTheme(c echo.Context) (*models.Theme, bool) {
	if !h.profilesRuntimeOn() {
		return nil, false
	}
	pid := requestProfileID(c)
	if pid <= 0 {
		return nil, false
	}
	t, found, err := h.settings.Theme(c.Request().Context(), pid)
	if err != nil || !found {
		return nil, false
	}
	return t, true
}

func (h *Hooks) SaveProfileTheme(c echo.Context, t *models.Theme) (bool, error) {
	if !h.profilesRuntimeOn() {
		return false, nil
	}
	pid := requestProfileID(c)
	if pid <= 0 {
		return false, nil
	}
	if cur, ok := h.ProfileTheme(c); ok && t.HomeItems == nil {
		t.HomeItems = cur.HomeItems
	}
	t.ID = 1
	if err := h.settings.SaveTheme(c.Request().Context(), pid, t); err != nil {
		return true, httpx.Error(c, err)
	}
	return true, httpx.Data(c, t)
}

//----------------------------------------------------------------------------------------------------------------------
// Torrent auto-select (hooks in torrent_search.go)

func (h *Hooks) ProfileAutoSelect(c echo.Context) (bool, *anime.AutoSelectProfile, error) {
	if !h.profilesRuntimeOn() {
		return false, nil, nil
	}
	if pid := requestProfileID(c); pid > 0 {
		p, found, err := h.settings.AutoSelect(c.Request().Context(), pid)
		if err != nil {
			return true, nil, err
		}
		if found {
			return true, p, nil
		}
	}
	// No profile auto-select: the global one (never the playing profile's).
	p, err := db_bridge.GetGlobalAutoSelectProfile(h.App.Database())
	return true, p, err
}

func (h *Hooks) SaveProfileAutoSelect(c echo.Context, p *anime.AutoSelectProfile) (bool, *anime.AutoSelectProfile, error) {
	pid := requestProfileID(c)
	if !h.profilesRuntimeOn() || pid <= 0 {
		return false, nil, nil
	}
	if err := h.settings.SaveAutoSelect(c.Request().Context(), pid, p); err != nil {
		return true, nil, err
	}
	saved, _, err := h.settings.AutoSelect(c.Request().Context(), pid)
	return true, saved, err
}

func (h *Hooks) DeleteProfileAutoSelect(c echo.Context) (bool, error) {
	pid := requestProfileID(c)
	if !h.profilesRuntimeOn() || pid <= 0 {
		return false, nil
	}
	return true, h.settings.DeleteAutoSelect(c.Request().Context(), pid)
}
