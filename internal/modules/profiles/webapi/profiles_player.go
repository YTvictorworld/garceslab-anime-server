package webapi

// Garceslab Anime (phase 4): player preferences per profile (plan §3.7.3).
// The TV app and the web player load them when a profile is selected and save
// their changes back, so the preferences follow the profile between devices.
// Four of them are shared by the TV and the web (#393, contracts/settings/player_shared.go).

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/shared/httpx"

	"github.com/labstack/echo/v4"
)

func (h *Handler) registerProfilePlayerRoutes(v1 *echo.Group) {
	v1.GET("/profiles/me/player-prefs", h.HandleGetMyPlayerPrefs)
	v1.PATCH("/profiles/me/player-prefs", h.HandlePatchMyPlayerPrefs)
}

// HandleGetMyPlayerPrefs
//
//	@summary returns the current profile's player preferences: shared (the settings the TV and the web share) and one section per client (tv, web).
//	@desc Empty sections mean the profile has not saved any yet: the client keeps its local values. "shared" holds the subtitle and audio languages, skip filler and recaps, and the time zone; a profile saved before it gets them from the device sections (a real choice over an app's default, then the TV's copy). When the profile has a tv section, it is returned with a copy of the shared values for older TV apps. A profile without shared values answers "shared": {}.
//	@route /api/v1/profiles/me/player-prefs [GET]
//	@returns settings.PlayerPrefs
func (h *Handler) HandleGetMyPlayerPrefs(c echo.Context) error {
	p, err := h.requireProfile(c)
	if p == nil {
		return err
	}
	prefs, err := h.settings.PlayerPrefs(c.Request().Context(), p.ID)
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, prefs)
}

// HandlePatchMyPlayerPrefs
//
//	@summary updates the current profile's player preferences.
//	@desc Only the sections and fields sent change. "shared" and "tv": the fields sent replace the saved ones. "web": videoCore and mediaCore are replaced as a whole. A section set to null is cleared ("shared": null clears the shared settings everywhere). "shared" wins over the copies of its fields in "tv" and "web", which still change the shared value for older clients when they differ from it.
//	@route /api/v1/profiles/me/player-prefs [PATCH]
//	@returns settings.PlayerPrefs
func (h *Handler) HandlePatchMyPlayerPrefs(c echo.Context) error {
	// The request body (for the generated client types); the handler reads it
	// as a patch so that null can clear a section.
	type body struct {
		Shared *settings.SharedPlayerPrefs `json:"shared,omitempty"`
		TV     *settings.TVPlayerPrefs     `json:"tv,omitempty"`
		Web    *settings.WebPlayerPrefs    `json:"web,omitempty"`
	}

	p, err := h.requireProfile(c)
	if p == nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request().Body, settings.MaxPlayerPrefsBytes+1))
	if err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	if len(raw) > settings.MaxPlayerPrefsBytes {
		return httpx.StatusError(c, http.StatusRequestEntityTooLarge, fmt.Errorf("%w: player preferences are too large", settings.ErrInvalidSetting))
	}
	var patch settings.PlayerPrefsPatch
	if err := json.Unmarshal(raw, &patch); err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, fmt.Errorf("%w: %v", settings.ErrInvalidSetting, err))
	}
	prefs, err := h.settings.PatchPlayerPrefs(c.Request().Context(), p.ID, patch)
	if err != nil {
		return h.respondProfileSettingsError(c, err)
	}
	return httpx.Data(c, prefs)
}
