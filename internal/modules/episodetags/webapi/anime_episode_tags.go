// Package webapi holds the episode tags module's HTTP handlers. module.go mounts them under
// /api/v1 (Routes), with the same middleware as the legacy routes.
package webapi

// Garceslab Anime: canon/filler/recap episode tags (internal/modules/episodetags).

import (
	"seanime/internal/modules/episodetags/contracts"
	"seanime/internal/shared/httpx"
	"strconv"

	"github.com/labstack/echo/v4"
)

// Handler serves the module's endpoints.
type Handler struct {
	service contracts.Service
}

// NewHandler returns the handlers of the module.
func NewHandler(service contracts.Service) *Handler {
	return &Handler{service: service}
}

// HandleGetAnimeEpisodeTags
//
//	@summary returns canon/filler/recap tags for the episodes of an anime.
//	@desc Tags come from MyAnimeList data via Jikan-compatible APIs (Tenrai, jikan-edge, Jikan), looked up by the media's MAL id.
//	@desc It never waits for the network: "status" is "ready" (tags in "episodes"), "pending" (nothing cached yet, a background
//	@desc fetch is running; ask again in a few seconds) or "unavailable" (no MAL id, not on MAL, providers down, disabled or offline).
//	@desc "episodes" maps the episode number (MAL numbering = the episode list's episodeNumber) to "canon", "filler", "recap" or "mixed".
//	@desc "hasNonCanon" is true when at least one episode is not canon; clients show tags only then.
//	@desc Tags are cached in the data directory: refreshed daily while the anime airs, every 30 days once finished.
//	@param id - int - true - "AniList anime media ID"
//	@route /api/v1/anime/episode-tags/{id} [GET]
//	@returns contracts.Response
func (h *Handler) HandleGetAnimeEpisodeTags(c echo.Context) error {
	mId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return httpx.Error(c, err)
	}
	return httpx.Data(c, h.service.ForMedia(c.Request().Context(), mId))
}
