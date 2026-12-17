// Package webapi holds the title index module's HTTP handler. module.go mounts it under /api/v1
// (Routes), with the same middleware as the legacy routes.
package webapi

// Garceslab Anime: prefix typeahead suggestions from the local title index.

import (
	titleindex "seanime/internal/modules/titleindex/contracts"
	"seanime/internal/shared/httpx"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
)

// Handler serves the module's endpoint.
type Handler struct {
	service titleindex.Service
}

// NewHandler returns the handler of the module; service is nil when the index is disabled.
func NewHandler(service titleindex.Service) *Handler {
	return &Handler{service: service}
}

// Routes adds the module's route to the /api/v1 group.
func (h *Handler) Routes(v1 *echo.Group) {
	v1.GET("/search/suggest", h.HandleSearchSuggest)
}

const (
	searchSuggestDefaultLimit = 8
	searchSuggestMaxLimit     = 25
	searchSuggestMaxQuery     = 100
)

// HandleSearchSuggest
//
//	@summary returns anime that match the start of a title, for search as you type.
//	@desc Query parameters: "q" (the typed text) and "limit" (1-25, default 8).
//	@desc Matches every title and synonym of the local title index (manami-project's anime-offline-database, ODbL),
//	@desc ranked exact > prefix > word prefix > substring, then TV first and by popularity. "mediaId" is the AniList id.
//	@desc Returns an empty list while the index isn't downloaded or when it is disabled; clients then fall back to the AniList search.
//	@route /api/v1/search/suggest [GET]
//	@returns []titleindex.Suggestion
func (h *Handler) HandleSearchSuggest(c echo.Context) error {
	q := strings.TrimSpace(c.QueryParam("q"))
	if len(q) > searchSuggestMaxQuery {
		q = q[:searchSuggestMaxQuery]
	}
	limit := searchSuggestDefaultLimit
	if v, err := strconv.Atoi(c.QueryParam("limit")); err == nil && v > 0 {
		limit = min(v, searchSuggestMaxLimit)
	}

	var ret []titleindex.Suggestion
	if h.service != nil {
		ret = h.service.Search(q, limit)
	}
	if ret == nil {
		ret = []titleindex.Suggestion{}
	}
	return httpx.Data(c, ret)
}
