package webapi

// Garceslab Anime: the current profile's custom lists and list activity (plan §3.5, §3.11). The
// routes moved here from internal/handlers/profiles_data.go in refactor step S-12; the file keeps
// its name, so the web's endpoint group (API_ENDPOINTS.PROFILES_DATA) is the same.

import (
	"context"
	"errors"
	"net/http"
	lists "seanime/internal/modules/library/contracts/lists"
	"seanime/internal/shared/httpx"
	"strconv"

	"github.com/labstack/echo/v4"
)

//----------------------------------------------------------------------------------------------------------------------
// Custom lists and activity

func (h *Handler) myPlatform(c echo.Context) (lists.ProfileList, error) {
	p, err := h.requireProfile(c)
	if p == nil {
		return nil, err
	}
	return h.lists().For(p.ID), nil
}

func (h *Handler) afterListChange(c echo.Context) {
	h.refresh(context.WithoutCancel(c.Request().Context()))
}

func (h *Handler) respondListError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, lists.ErrCustomListNotFound), errors.Is(err, lists.ErrMediaNotFound):
		return httpx.StatusError(c, http.StatusNotFound, err)
	case errors.Is(err, lists.ErrInvalidListName):
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	return httpx.Error(c, err)
}

// HandleGetMyCustomLists
//
//	@summary returns the current profile's anime custom lists.
//	@route /api/v1/profiles/me/lists [GET]
//	@returns []lists.ProfileCustomList
func (h *Handler) HandleGetMyCustomLists(c echo.Context) error {
	p, err := h.myPlatform(c)
	if p == nil {
		return err
	}
	lists, err := p.CustomLists(c.Request().Context())
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, lists)
}

// HandleCreateMyCustomList
//
//	@summary creates a custom list in the current profile.
//	@route /api/v1/profiles/me/lists [POST]
//	@returns []lists.ProfileCustomList
func (h *Handler) HandleCreateMyCustomList(c echo.Context) error {
	p, err := h.myPlatform(c)
	if p == nil {
		return err
	}
	var b struct {
		Name string `json:"name"`
	}
	if err := c.Bind(&b); err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	if _, err := p.CreateCustomList(c.Request().Context(), b.Name); err != nil {
		return h.respondListError(c, err)
	}
	h.afterListChange(c)
	return h.HandleGetMyCustomLists(c)
}

func listParams(c echo.Context) (int64, int, error) {
	listID, err := strconv.ParseInt(c.Param("listId"), 10, 64)
	if err != nil || listID <= 0 {
		return 0, 0, lists.ErrCustomListNotFound
	}
	mediaID := 0
	if c.Param("mediaId") != "" {
		mediaID, err = strconv.Atoi(c.Param("mediaId"))
		if err != nil || mediaID <= 0 {
			return 0, 0, lists.ErrMediaNotFound
		}
	}
	return listID, mediaID, nil
}

// HandleDeleteMyCustomList
//
//	@summary deletes a custom list of the current profile (the entries stay in the list).
//	@route /api/v1/profiles/me/lists/{listId} [DELETE]
//	@param listId - int - true - "The custom list ID"
//	@returns bool
func (h *Handler) HandleDeleteMyCustomList(c echo.Context) error {
	p, err := h.myPlatform(c)
	if p == nil {
		return err
	}
	listID, _, err := listParams(c)
	if err != nil {
		return h.respondListError(c, err)
	}
	if err := p.DeleteCustomList(c.Request().Context(), listID); err != nil {
		return h.respondListError(c, err)
	}
	h.afterListChange(c)
	return httpx.Data(c, true)
}

// HandleAddToMyCustomList
//
//	@summary adds a media of the current profile's list to one of its custom lists.
//	@route /api/v1/profiles/me/lists/{listId}/items/{mediaId} [POST]
//	@param listId - int - true - "The custom list ID"
//	@param mediaId - int - true - "The AniList media ID"
//	@returns bool
func (h *Handler) HandleAddToMyCustomList(c echo.Context) error {
	return h.setInMyCustomList(c, true)
}

// HandleRemoveFromMyCustomList
//
//	@summary removes a media from one of the current profile's custom lists.
//	@route /api/v1/profiles/me/lists/{listId}/items/{mediaId} [DELETE]
//	@param listId - int - true - "The custom list ID"
//	@param mediaId - int - true - "The AniList media ID"
//	@returns bool
func (h *Handler) HandleRemoveFromMyCustomList(c echo.Context) error {
	return h.setInMyCustomList(c, false)
}

func (h *Handler) setInMyCustomList(c echo.Context, in bool) error {
	p, err := h.myPlatform(c)
	if p == nil {
		return err
	}
	listID, mediaID, err := listParams(c)
	if err != nil {
		return h.respondListError(c, err)
	}
	if err := p.SetInCustomList(c.Request().Context(), listID, mediaID, in); err != nil {
		return h.respondListError(c, err)
	}
	h.afterListChange(c)
	return httpx.Data(c, true)
}

// HandleGetMyActivity
//
//	@summary returns the current profile's latest list activity ("recently watched", changes).
//	@route /api/v1/profiles/me/activity [GET]
//	@returns []lists.ProfileActivity
func (h *Handler) HandleGetMyActivity(c echo.Context) error {
	p, err := h.requireProfile(c)
	if p == nil {
		return err
	}
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	ret, err := h.lists().For(p.ID).Activity(c.Request().Context(), limit)
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, ret)
}
