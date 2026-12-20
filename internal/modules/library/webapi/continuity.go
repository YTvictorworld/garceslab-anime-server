package webapi

import (
	continuity "seanime/internal/modules/library/contracts/continuity"
	"seanime/internal/shared/httpx"
	"strconv"

	"github.com/labstack/echo/v4"
)

// HandleUpdateContinuityWatchHistoryItem
//
//	@summary Updates watch history item.
//	@desc This endpoint is used to update a watch history item.
//	@desc Since this is low priority, we ignore any errors.
//	@route /api/v1/continuity/item [PATCH]
//	@returns bool
func (h *WebHandler) HandleUpdateContinuityWatchHistoryItem(c echo.Context) error {
	type body struct {
		Options continuity.UpdateWatchHistoryItemOptions `json:"options"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	err := h.App.ContinuityManager().UpdateWatchHistoryItemCtx(c.Request().Context(), &b.Options) // profiles-hook
	if err != nil {
		// Ignore the error
		return httpx.Error(c, err)
	}

	return httpx.Data(c, true)
}

// HandleGetContinuityWatchHistoryItem
//
//	@summary Returns a watch history item.
//	@desc This endpoint is used to retrieve a watch history item.
//	@route /api/v1/continuity/item/{id} [GET]
//	@param id - int - true - "AniList anime media ID"
//	@returns continuity.WatchHistoryItemResponse
func (h *WebHandler) HandleGetContinuityWatchHistoryItem(c echo.Context) error {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return httpx.Error(c, err)
	}

	if !h.App.ContinuityManager().GetSettingsCtx(c.Request().Context()).WatchContinuityEnabled { // profiles-hook
		return httpx.Data(c, &continuity.WatchHistoryItemResponse{
			Item:  nil,
			Found: false,
		})
	}

	resp := h.App.ContinuityManager().GetWatchHistoryItemCtx(c.Request().Context(), id) // profiles-hook
	return httpx.Data(c, resp)
}

// HandleGetContinuityWatchHistory
//
//	@summary Returns the continuity watch history
//	@desc This endpoint is used to retrieve all watch history items.
//	@route /api/v1/continuity/history [GET]
//	@returns continuity.WatchHistory
func (h *WebHandler) HandleGetContinuityWatchHistory(c echo.Context) error {
	if !h.App.ContinuityManager().GetSettingsCtx(c.Request().Context()).WatchContinuityEnabled { // profiles-hook
		ret := make(map[int]*continuity.WatchHistoryItem)
		return httpx.Data(c, ret)
	}

	resp := h.App.ContinuityManager().GetWatchHistoryCtx(c.Request().Context()) // profiles-hook
	return httpx.Data(c, resp)
}
