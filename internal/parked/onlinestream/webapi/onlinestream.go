// Package webapi keeps the routes of online streaming, a parked feature (see ../README.md). The
// handlers keep their names, @route comments and request bodies, and the file keeps the name
// onlinestream.go, so the generated API types of the web and the TV (API_ENDPOINTS.ONLINESTREAM)
// don't change. Every route answers 501 feature_parked, except the two the TV app's "Online" tab
// calls by itself when it opens (episode list, mapping): they answer an empty result (owner's
// decision), so a server with online streaming turned on shows no error until the TV hides the tab.
package webapi

import (
	hibikeonlinestream "seanime/internal/modules/extensions/contracts/hibike/onlinestream"
	"seanime/internal/parked/onlinestream/contracts"
	"seanime/internal/shared/httpx"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Feature is the name in the answer of every parked route.
const Feature = "Online streaming"

// Handler serves the parked routes.
type Handler struct{}

// NewHandler returns the parked routes' handlers.
func NewHandler() *Handler { return &Handler{} }

// The manual search route returns this type (see its @returns).
var _ []hibikeonlinestream.SearchResult

// HandleGetOnlineStreamEpisodeList
//
//	@summary returns the episode list for the given media and provider.
//	@desc It returns the episode list for the given media and provider.
//	@desc The episodes are cached using a file cache.
//	@desc The episode list is just a list of episodes with no video sources, it's what the client uses to display the episodes and subsequently fetch the sources.
//	@desc The episode list might be nil or empty if nothing could be found, but the media will always be returned.
//	@route /api/v1/onlinestream/episode-list [POST]
//	@returns contracts.EpisodeListResponse
func (h *Handler) HandleGetOnlineStreamEpisodeList(c echo.Context) error {
	type body struct {
		MediaId  int    `json:"mediaId"`
		Dubbed   bool   `json:"dubbed"`
		Provider string `json:"provider,omitempty"` // Can be empty since we still have the media id
	}
	// Empty answer, not 501: the TV app asks for it by itself (see the package comment).
	return httpx.Data(c, &contracts.EpisodeListResponse{Episodes: []*contracts.Episode{}})
}

// HandleGetOnlineStreamEpisodeSource
//
//	@summary returns the video sources for the given media, episode number and provider.
//	@route /api/v1/onlinestream/episode-source [POST]
//	@returns contracts.EpisodeSource
func (h *Handler) HandleGetOnlineStreamEpisodeSource(c echo.Context) error {
	type body struct {
		EpisodeNumber int    `json:"episodeNumber"`
		MediaId       int    `json:"mediaId"`
		Provider      string `json:"provider"`
		Dubbed        bool   `json:"dubbed"`
		Refresh       bool   `json:"refresh,omitempty"`
	}
	return parking.Respond(c, Feature)
}

// HandleOnlineStreamEmptyCache
//
//	@summary empties the cache for the given media.
//	@route /api/v1/onlinestream/cache [DELETE]
//	@returns bool
func (h *Handler) HandleOnlineStreamEmptyCache(c echo.Context) error {
	type body struct {
		MediaId int `json:"mediaId"`
	}
	return parking.Respond(c, Feature)
}

// HandleOnlinestreamManualSearch
//
//	@summary returns search results for a manual search.
//	@desc Returns search results for a manual search.
//	@route /api/v1/onlinestream/search [POST]
//	@returns []hibikeonlinestream.SearchResult
func (h *Handler) HandleOnlinestreamManualSearch(c echo.Context) error {
	type body struct {
		Provider string `json:"provider"`
		Query    string `json:"query"`
		Dubbed   bool   `json:"dubbed"`
	}
	return parking.Respond(c, Feature)
}

// HandleOnlinestreamManualMapping
//
//	@summary manually maps an anime entry to an anime ID from the provider.
//	@desc This is used to manually map an anime entry to an anime ID from the provider.
//	@desc The client should re-fetch the chapter container after this.
//	@route /api/v1/onlinestream/manual-mapping [POST]
//	@returns bool
func (h *Handler) HandleOnlinestreamManualMapping(c echo.Context) error {
	type body struct {
		Provider string `json:"provider"`
		MediaId  int    `json:"mediaId"`
		AnimeId  string `json:"animeId"`
	}
	return parking.Respond(c, Feature)
}

// HandleGetOnlinestreamMapping
//
//	@summary returns the mapping for an anime entry.
//	@desc This is used to get the mapping for an anime entry.
//	@desc An empty string is returned if there's no manual mapping. If there is, the anime ID will be returned.
//	@route /api/v1/onlinestream/get-mapping [POST]
//	@returns contracts.MappingResponse
func (h *Handler) HandleGetOnlinestreamMapping(c echo.Context) error {
	type body struct {
		Provider string `json:"provider"`
		MediaId  int    `json:"mediaId"`
	}
	// Empty answer, not 501: the TV app asks for it by itself (see the package comment).
	return httpx.Data(c, contracts.MappingResponse{})
}

// HandleRemoveOnlinestreamMapping
//
//	@summary removes the mapping for an anime entry.
//	@desc This is used to remove the mapping for an anime entry.
//	@desc The client should re-fetch the chapter container after this.
//	@route /api/v1/onlinestream/remove-mapping [POST]
//	@returns bool
func (h *Handler) HandleRemoveOnlinestreamMapping(c echo.Context) error {
	type body struct {
		Provider string `json:"provider"`
		MediaId  int    `json:"mediaId"`
	}
	return parking.Respond(c, Feature)
}
