package webapi

import (
	"errors"
	"fmt"
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/modules/catalog/contracts/anilist"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/shared/httpx"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"
)

// HandleGetAnimeCollection
//
//	@summary returns the user's AniList anime collection.
//	@desc Calling GET will return the cached anime collection.
//	@desc The manga collection is also refreshed in the background, and upon completion, a WebSocket event is sent.
//	@desc Calling POST will refetch both the anime and manga collections.
//	@returns anilist.AnimeCollection
//	@route /api/v1/anilist/collection [GET,POST]
func (h *Handler) HandleGetAnimeCollection(c echo.Context) error {

	bypassCache := c.Request().Method == "POST"

	if !bypassCache {
		// Get the user's anilist collection
		animeCollection, err := h.App.GetAnimeCollectionCtx(c.Request().Context(), false)
		if err != nil {
			return httpx.Error(c, err)
		}
		return httpx.Data(c, animeCollection)
	}

	animeCollection, err := h.App.RefreshAnimeCollectionCtx(c.Request().Context())
	if err != nil {
		return httpx.Error(c, err)
	}

	go func() {
		_, _ = h.App.RefreshMangaCollection()
	}()

	return httpx.Data(c, animeCollection)
}

// HandleGetRawAnimeCollection
//
//	@summary returns the user's AniList anime collection without filtering out custom lists.
//	@desc Calling GET will return the cached anime collection.
//	@returns anilist.AnimeCollection
//	@route /api/v1/anilist/collection/raw [GET,POST]
func (h *Handler) HandleGetRawAnimeCollection(c echo.Context) error {

	bypassCache := c.Request().Method == "POST"

	// Get the user's anilist collection
	animeCollection, err := h.App.GetRawAnimeCollectionCtx(c.Request().Context(), bypassCache)
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, animeCollection)
}

// HandleGetRawAnimeCollectionTags
//
//	@summary returns the AniList tags for the user's raw anime collection.
//	@desc This runs a dedicated AniList tags query used by the lists page filters.
//	@returns anilist.MediaTagMap
//	@route /api/v1/anilist/collection/raw/tags [GET]
func (h *Handler) HandleGetRawAnimeCollectionTags(c echo.Context) error {
	h.App.OnRefreshAnilistCollectionFuncs().Set("HandleGetRawAnimeCollectionTags", func() {
		h.tagsCache.Store(nil)
	})

	if tags := h.tagsCache.Load(); tags != nil {
		return httpx.Data(c, *tags)
	}

	userName := h.App.GetUsername()
	if userName == "" || h.App.GetUser().IsSimulated {
		return httpx.Data(c, anilist.MediaTagMap{})
	}

	ret, err := h.App.AnilistPlatformRef().Get().GetAnilistClient().AnimeCollectionTags(c.Request().Context(), &userName)
	if err != nil {
		return httpx.Error(c, err)
	}

	tags := anilist.MediaTagMapFromAnimeCollectionTags(ret)
	h.tagsCache.Store(&tags)

	return httpx.Data(c, tags)
}

// HandleEditAnilistListEntry
//
//	@summary updates the user's list entry on Anilist.
//	@desc This is used to edit an entry on AniList.
//	@desc The "type" field is used to determine if the entry is an anime or manga and refreshes the collection accordingly.
//	@desc The client should refetch collection-dependent queries after this mutation.
//	@returns true
//	@route /api/v1/anilist/list-entry [POST]
func (h *Handler) HandleEditAnilistListEntry(c echo.Context) error {

	type body struct {
		MediaId   *int                     `json:"mediaId"`
		Status    *anilist.MediaListStatus `json:"status"`
		Score     *int                     `json:"score"`
		Progress  *int                     `json:"progress"`
		StartDate *anilist.FuzzyDateInput  `json:"startedAt"`
		EndDate   *anilist.FuzzyDateInput  `json:"completedAt"`
		Type      string                   `json:"type"`
	}

	p := new(body)
	if err := c.Bind(p); err != nil {
		return httpx.Error(c, err)
	}

	err := h.App.AnilistPlatformRef().Get().UpdateEntry(
		c.Request().Context(),
		*p.MediaId,
		p.Status,
		p.Score,
		p.Progress,
		p.StartDate,
		p.EndDate,
	)
	if err != nil {
		return httpx.Error(c, err)
	}

	switch p.Type {
	case "anime":
		_, _ = h.App.RefreshAnimeCollectionCtx(c.Request().Context())
	case "manga":
		_, _ = h.App.RefreshMangaCollection()
	default:
		_, _ = h.App.RefreshAnimeCollectionCtx(c.Request().Context())
		_, _ = h.App.RefreshMangaCollection()
	}

	return httpx.Data(c, true)
}

//----------------------------------------------------------------------------------------------------------------------------------------------------

// HandleGetAnilistAnimeDetails
//
//	@summary returns more details about an AniList anime entry.
//	@desc This fetches more fields omitted from the base queries.
//	@param id - int - true - "The AniList anime ID"
//	@returns anilist.AnimeDetailsById_Media
//	@route /api/v1/anilist/media-details/{id} [GET]
func (h *Handler) HandleGetAnilistAnimeDetails(c echo.Context) error {

	mId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return httpx.Error(c, err)
	}

	if details, ok := h.detailsCache.Get(mId); ok {
		return httpx.Data(c, details)
	}
	details, err := h.App.AnilistPlatformRef().Get().GetAnimeDetails(c.Request().Context(), mId)
	if err != nil {
		return httpx.Error(c, err)
	}
	h.detailsCache.Set(mId, details)

	return httpx.Data(c, details)
}

//----------------------------------------------------------------------------------------------------------------------------------------------------

// HandleGetAnilistStudioDetails
//
//	@summary returns details about a studio.
//	@desc This fetches media produced by the studio.
//	@param id - int - true - "The AniList studio ID"
//	@returns anilist.StudioDetails
//	@route /api/v1/anilist/studio-details/{id} [GET]
func (h *Handler) HandleGetAnilistStudioDetails(c echo.Context) error {

	mId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return httpx.Error(c, err)
	}

	if details, ok := h.studioDetailsMap.Get(mId); ok {
		return httpx.Data(c, details)
	}
	details, err := h.App.AnilistPlatformRef().Get().GetStudioDetails(c.Request().Context(), mId)
	if err != nil {
		return httpx.Error(c, err)
	}

	go func() {
		if details != nil {
			h.studioDetailsMap.Set(mId, details)
		}
	}()

	return httpx.Data(c, details)
}

//----------------------------------------------------------------------------------------------------------------------------------------------------

// HandleDeleteAnilistListEntry
//
//	@summary deletes an entry from the user's AniList list.
//	@desc This is used to delete an entry on AniList.
//	@desc The "type" field is used to determine if the entry is an anime or manga and refreshes the collection accordingly.
//	@desc The client should refetch collection-dependent queries after this mutation.
//	@route /api/v1/anilist/list-entry [DELETE]
//	@returns bool
func (h *Handler) HandleDeleteAnilistListEntry(c echo.Context) error {

	type body struct {
		MediaId *int    `json:"mediaId"`
		Type    *string `json:"type"`
	}

	p := new(body)
	if err := c.Bind(p); err != nil {
		return httpx.Error(c, err)
	}

	if p.Type == nil || p.MediaId == nil {
		return httpx.Error(c, errors.New("missing parameters"))
	}

	var listEntryID int

	switch *p.Type {
	case "anime":
		// Get the list entry ID
		animeCollection, err := h.App.GetAnimeCollectionCtx(c.Request().Context(), false)
		if err != nil {
			return httpx.Error(c, err)
		}

		listEntry, found := animeCollection.GetListEntryFromAnimeId(*p.MediaId)
		if !found {
			return httpx.Error(c, errors.New("list entry not found"))
		}
		listEntryID = listEntry.ID
	case "manga":
		// Get the list entry ID
		mangaCollection, err := h.App.GetMangaCollectionCtx(c.Request().Context(), false)
		if err != nil {
			return httpx.Error(c, err)
		}

		listEntry, found := mangaCollection.GetListEntryFromMangaId(*p.MediaId)
		if !found {
			return httpx.Error(c, errors.New("list entry not found"))
		}
		listEntryID = listEntry.ID
	}

	// Delete the list entry
	err := h.App.AnilistPlatformRef().Get().DeleteEntry(c.Request().Context(), *p.MediaId, listEntryID)
	if err != nil {
		return httpx.Error(c, err)
	}

	switch *p.Type {
	case "anime":
		_, _ = h.App.RefreshAnimeCollectionCtx(c.Request().Context())
	case "manga":
		_, _ = h.App.RefreshMangaCollection()
	}

	return httpx.Data(c, true)
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// HandleAnilistListAnime
//
//	@summary returns a list of anime based on the search parameters.
//	@desc This is used by the "Discover" and "Advanced Search".
//	@route /api/v1/anilist/list-anime [POST]
//	@returns anilist.ListAnime
func (h *Handler) HandleAnilistListAnime(c echo.Context) error {

	type body struct {
		Page                *int                   `json:"page,omitempty"`
		Search              *string                `json:"search,omitempty"`
		PerPage             *int                   `json:"perPage,omitempty"`
		Sort                []*anilist.MediaSort   `json:"sort,omitempty"`
		Status              []*anilist.MediaStatus `json:"status,omitempty"`
		Genres              []*string              `json:"genres,omitempty"`
		Tags                []*string              `json:"tags,omitempty"`
		AverageScoreGreater *int                   `json:"averageScore_greater,omitempty"`
		Season              *anilist.MediaSeason   `json:"season,omitempty"`
		SeasonYear          *int                   `json:"seasonYear,omitempty"`
		Format              *anilist.MediaFormat   `json:"format,omitempty"`
		IsAdult             *bool                  `json:"isAdult,omitempty"`
		CountryOfOrigin     *string                `json:"countryOfOrigin,omitempty"`
	}

	p := new(body)
	if err := c.Bind(p); err != nil {
		return httpx.Error(c, err)
	}

	if p.Page == nil || p.PerPage == nil {
		*p.Page = 1
		*p.PerPage = 20
	}

	var isAdult *bool = nil
	if p.IsAdult != nil {
		isAdult = new(*p.IsAdult && h.App.Settings().GetAnilist().EnableAdultContent)
	}

	cacheKey := anilistapi.ListAnimeCacheKey(
		p.Page,
		p.Search,
		p.PerPage,
		p.Sort,
		p.Status,
		p.Genres,
		p.Tags,
		p.AverageScoreGreater,
		p.Season,
		p.SeasonYear,
		p.Format,
		isAdult,
		p.CountryOfOrigin,
	)

	cached, ok := h.anilistListAnimeCache.Get(cacheKey)
	if ok {
		return httpx.Data(c, cached)
	}

	ret, err := anilistapi.ListAnimeM(
		h.App.AnilistPlatformRef().Get().GetAnilistClient(),
		p.Page,
		p.Search,
		p.PerPage,
		p.Sort,
		p.Status,
		p.Genres,
		p.Tags,
		p.AverageScoreGreater,
		p.Season,
		p.SeasonYear,
		p.Format,
		isAdult,
		p.CountryOfOrigin,
		h.App.Logger(),
		h.App.GetUserAnilistToken(),
	)
	if err != nil {
		return httpx.Error(c, err)
	}

	if ret != nil {
		h.anilistListAnimeCache.SetT(cacheKey, ret, time.Minute*10)
	}

	return httpx.Data(c, ret)
}

// HandleAnilistListRecentAiringAnime
//
//	@summary returns a list of recently aired anime.
//	@desc This is used by the "Schedule" page to display recently aired anime.
//	@route /api/v1/anilist/list-recent-anime [POST]
//	@returns anilist.ListRecentAnime
func (h *Handler) HandleAnilistListRecentAiringAnime(c echo.Context) error {

	type body struct {
		Page            *int                  `json:"page,omitempty"`
		Search          *string               `json:"search,omitempty"`
		PerPage         *int                  `json:"perPage,omitempty"`
		AiringAtGreater *int                  `json:"airingAt_greater,omitempty"`
		AiringAtLesser  *int                  `json:"airingAt_lesser,omitempty"`
		NotYetAired     *bool                 `json:"notYetAired,omitempty"`
		Sort            []*anilist.AiringSort `json:"sort,omitempty"`
	}

	p := new(body)
	if err := c.Bind(p); err != nil {
		return httpx.Error(c, err)
	}

	if p.Page == nil || p.PerPage == nil {
		*p.Page = 1
		*p.PerPage = 50
	}

	cacheKey := fmt.Sprintf("%v-%v-%v-%v-%v-%v-%v", p.Page, p.Search, p.PerPage, p.AiringAtGreater, p.AiringAtLesser, p.NotYetAired, p.Sort)

	cached, ok := h.anilistListRecentAnimeCache.Get(cacheKey)
	if ok {
		return httpx.Data(c, cached)
	}

	ret, err := anilistapi.ListRecentAiringAnimeM(
		h.App.AnilistPlatformRef().Get().GetAnilistClient(),
		p.Page,
		p.Search,
		p.PerPage,
		p.AiringAtGreater,
		p.AiringAtLesser,
		p.NotYetAired,
		p.Sort,
		h.App.Logger(),
		h.App.GetUserAnilistToken(),
	)
	if err != nil {
		return httpx.Error(c, err)
	}

	h.anilistListRecentAnimeCache.SetT(cacheKey, ret, time.Hour*1)

	return httpx.Data(c, ret)
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// HandleAnilistListMissedSequels
//
//	@summary returns a list of sequels not in the user's list.
//	@desc This is used by the "Discover" page to display sequels the user may have missed.
//	@route /api/v1/anilist/list-missed-sequels [GET]
//	@returns []anilist.BaseAnime
func (h *Handler) HandleAnilistListMissedSequels(c echo.Context) error {

	cached, ok := h.anilistMissedSequelsCache.Get(profiles.IDFromContext(c.Request().Context())) // profiles-hook
	if ok {
		return httpx.Data(c, cached)
	}

	// Get complete anime collection
	animeCollection, err := h.App.AnilistPlatformRef().Get().GetAnimeCollectionWithRelations(c.Request().Context())
	if err != nil {
		return httpx.Error(c, err)
	}

	ret, err := anilistapi.ListMissedSequels(
		h.App.HookManager(),
		h.App.AnilistPlatformRef().Get().GetAnilistClient(),
		animeCollection,
		h.App.Logger(),
		h.App.GetUserAnilistToken(),
	)
	if err != nil {
		return httpx.Error(c, err)
	}

	h.anilistMissedSequelsCache.SetT(profiles.IDFromContext(c.Request().Context()), ret, time.Hour*4)

	return httpx.Data(c, ret)
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// HandleGetAniListStats
//
//	@summary returns the anilist stats.
//	@desc This returns the AniList stats for the user.
//	@route /api/v1/anilist/stats [GET]
//	@returns anilist.Stats
func (h *Handler) HandleGetAniListStats(c echo.Context) error {
	h.App.AddOnRefreshAnilistCollectionFunc("HandleGetAniListStats", h.anilistStatsCache.Clear) // profiles-hook: local lists change often
	cached, ok := h.anilistStatsCache.Get(profiles.IDFromContext(c.Request().Context()))        // profiles-hook
	if ok {
		return httpx.Data(c, cached)
	}

	stats, err := h.App.AnilistPlatformRef().Get().GetViewerStats(c.Request().Context())
	if err != nil {
		return httpx.Error(c, err)
	}

	ret, err := anilistapi.GetStats(
		c.Request().Context(),
		stats,
	)
	if err != nil {
		return httpx.Error(c, err)
	}

	h.anilistStatsCache.SetT(profiles.IDFromContext(c.Request().Context()), ret, time.Hour*1)

	return httpx.Data(c, ret)
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// HandleGetAnilistCacheLayerStatus
//
//	@summary returns the status of the AniList cache layer.
//	@desc This returns the status of the AniList cache layer.
//	@route /api/v1/anilist/cache-layer/status [GET]
//	@returns bool
func (h *Handler) HandleGetAnilistCacheLayerStatus(c echo.Context) error {
	return httpx.Data(c, h.App.AnilistHealth().IsWorking.Load())
}

// HandleToggleAnilistCacheLayerStatus
//
//	@summary toggles the status of the AniList cache layer.
//	@desc This toggles the status of the AniList cache layer.
//	@route /api/v1/anilist/cache-layer/status [POST]
//	@returns bool
func (h *Handler) HandleToggleAnilistCacheLayerStatus(c echo.Context) error {
	h.App.AnilistHealth().IsWorking.Store(!h.App.AnilistHealth().IsWorking.Load())
	return httpx.Data(c, h.App.AnilistHealth().IsWorking.Load())
}
