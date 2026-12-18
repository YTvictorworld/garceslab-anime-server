// Package webapi is the library module's HTTP side: the current profile's lists (custom lists,
// favourites, the entry editor, "recently watched" and the list activity). The routes moved here
// from internal/handlers in refactor step S-12; their paths, answers and file names (the web's
// endpoint groups) are the same.
package webapi

import (
	"context"
	"errors"
	"net/http"
	lists "seanime/internal/modules/library/contracts/lists"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/shared/httpx"

	"github.com/labstack/echo/v4"
)

// Handler serves the per-profile list routes.
type Handler struct {
	// lists returns the per-profile lists (nil: the server has no profiles runtime).
	lists func() lists.Lists
	// refresh refreshes the anime collection of the profile in ctx after a list change.
	refresh func(ctx context.Context)
}

// NewHandler builds the handler. lists returns the per-profile lists (nil while the server has
// none); refresh refreshes the collection of the profile in ctx after a change.
func NewHandler(lists func() lists.Lists, refresh func(ctx context.Context)) *Handler {
	if refresh == nil {
		refresh = func(context.Context) {}
	}
	return &Handler{lists: lists, refresh: refresh}
}

// Routes adds the list routes to the /api/v1 group.
func (h *Handler) Routes(v1 *echo.Group) {
	v1.GET("/profiles/me/lists", h.HandleGetMyCustomLists)
	v1.POST("/profiles/me/lists", h.HandleCreateMyCustomList)
	v1.DELETE("/profiles/me/lists/:listId", h.HandleDeleteMyCustomList)
	v1.POST("/profiles/me/lists/:listId/items/:mediaId", h.HandleAddToMyCustomList)
	v1.DELETE("/profiles/me/lists/:listId/items/:mediaId", h.HandleRemoveFromMyCustomList)
	v1.GET("/profiles/me/activity", h.HandleGetMyActivity)
	h.registerProfileLibraryRoutes(v1)
}

// errProfilesUnavailable is the answer when the server has no per-profile lists.
var errProfilesUnavailable = errors.New("profiles are not available")

// requireProfile returns the request's profile, or answers 503 without per-profile lists and
// 401 PROFILE_REQUIRED without a profile.
func (h *Handler) requireProfile(c echo.Context) (*profiles.Profile, error) {
	if h.lists == nil || h.lists() == nil {
		return nil, httpx.StatusError(c, http.StatusServiceUnavailable, errProfilesUnavailable)
	}
	p := profiles.FromContext(c.Request().Context())
	if p == nil {
		return nil, httpx.StatusError(c, http.StatusUnauthorized, profiles.ErrProfileRequired)
	}
	return p, nil
}
