package webapi

// Garceslab Anime: the profiles block of the server status (plan §3.5). Refactor step S-19 (b)
// moved it here from internal/handlers/profiles_hooks.go, next to the status it fills.

import (
	profiles "seanime/internal/modules/profiles/contracts"

	"github.com/labstack/echo/v4"
)

// fillProfilesStatus adds the profiles block and the current profile to /status.
func (h *Handler) fillProfilesStatus(c echo.Context, status *Status) {
	if h.App == nil || h.App.Profiles() == nil || status == nil {
		return
	}
	st := h.App.Profiles().Status(c.Request().Context())
	status.Profiles = &st
	status.CurrentProfile = profiles.FromContext(c.Request().Context())

	if !h.App.HasProfilesRuntime() {
		return
	}
	// The server's AniList account is never exposed: the user is the profile.
	status.User = h.App.ProfileUser(status.CurrentProfile)
	if status.Settings != nil {
		status.Settings = h.App.EffectiveSettings(c.Request().Context(), status.Settings)
	}
	if t, ok := h.Profiles.ProfileTheme(c); ok {
		cp := *t
		cp.HomeItems = nil
		status.ThemeSettings = &cp
	}
}
