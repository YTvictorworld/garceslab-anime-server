package webapi

import (
	"fmt"
	"net/http"
	continuity "seanime/internal/modules/library/contracts/continuity"
	"seanime/internal/shared/httpx"
	"strconv"
	"strings"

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

// HandleGetContinuityEpisodeProgress
//
//	@summary Returns the saved position of each episode of an anime, for the current profile.
//	@desc Unlike /continuity/item/{id}, which keeps only the last episode opened of the anime, every episode keeps its own position.
//	@desc Sorted by episode number. Read-only. Returns an empty list when watch continuity is off or nothing was watched.
//	@route /api/v1/continuity/episodes/{mediaId} [GET]
//	@param mediaId - int - true - "AniList anime media ID"
//	@returns []continuity.EpisodeProgress
func (h *WebHandler) HandleGetContinuityEpisodeProgress(c echo.Context) error {
	id, err := parseMediaID(c.Param("mediaId"))
	if err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	ret, err := h.episodeProgress(c, []int{id})
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, ret[id])
}

// HandleGetContinuityEpisodeProgressBatch
//
//	@summary Returns the saved position of each episode of several anime, for the current profile.
//	@desc Query parameter: "mediaIds", comma-separated AniList anime media IDs (at most 100), e.g. ?mediaIds=1,2,3.
//	@desc The answer has every requested ID as a key, with its episodes' positions sorted by episode number (an empty list when there are none).
//	@desc Read-only. The lists are empty when watch continuity is off. A missing or empty "mediaIds" returns an empty object.
//	@route /api/v1/continuity/episodes [GET]
//	@returns continuity.EpisodeProgressByMedia
func (h *WebHandler) HandleGetContinuityEpisodeProgressBatch(c echo.Context) error {
	ids, err := parseMediaIDList(c.QueryParam("mediaIds"))
	if err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	ret, err := h.episodeProgress(c, ids)
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, ret)
}

// episodeProgress returns the per-episode positions of the request's profile, or empty lists when
// watch continuity is off for it (or the server has no watch history).
func (h *WebHandler) episodeProgress(c echo.Context, ids []int) (continuity.EpisodeProgressByMedia, error) {
	ctx := c.Request().Context()
	m := h.App.ContinuityManager()
	if m == nil {
		return emptyEpisodeProgress(ids), nil
	}
	if st := m.GetSettingsCtx(ctx); st == nil || !st.WatchContinuityEnabled { // profiles-hook
		return emptyEpisodeProgress(ids), nil
	}
	return m.GetEpisodeProgressCtx(ctx, ids) // profiles-hook
}

func emptyEpisodeProgress(ids []int) continuity.EpisodeProgressByMedia {
	ret := make(continuity.EpisodeProgressByMedia, len(ids))
	for _, id := range ids {
		ret[id] = []continuity.EpisodeProgress{}
	}
	return ret
}

// parseMediaID reads an AniList media ID: a positive whole number.
func parseMediaID(s string) (int, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 32)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid media ID %q", s)
	}
	return int(id), nil
}

// parseMediaIDList reads comma-separated media IDs, without repeats, in the order given. Empty
// items are skipped; more than continuity.MaxEpisodeProgressMedia IDs is an error.
func parseMediaIDList(s string) ([]int, error) {
	ids := []int{}
	seen := map[int]bool{}
	for part := range strings.SplitSeq(s, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		id, err := parseMediaID(part)
		if err != nil {
			return nil, err
		}
		if seen[id] {
			continue
		}
		if len(ids) == continuity.MaxEpisodeProgressMedia {
			return nil, fmt.Errorf("too many media IDs: at most %d", continuity.MaxEpisodeProgressMedia)
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, nil
}
