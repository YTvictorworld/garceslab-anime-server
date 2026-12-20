package webapi

import (
	"seanime/internal/catalog/anilistapi"
	"seanime/internal/manga"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/shared/httpx"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"
)

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// HandleGetAnilistMangaCollection
//
//	@summary returns the user's AniList manga collection.
//	@route /api/v1/manga/anilist/collection [GET]
//	@returns anilist.MangaCollection
func (h *Handler) HandleGetAnilistMangaCollection(c echo.Context) error {

	type body struct {
		BypassCache bool `json:"bypassCache"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	collection, err := h.App.GetMangaCollectionCtx(c.Request().Context(), b.BypassCache)
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, collection)
}

// HandleGetRawAnilistMangaCollection
//
//	@summary returns the user's AniList manga collection.
//	@route /api/v1/manga/anilist/collection/raw [GET,POST]
//	@returns anilist.MangaCollection
func (h *Handler) HandleGetRawAnilistMangaCollection(c echo.Context) error {

	bypassCache := c.Request().Method == "POST"

	// Get the user's anilist collection
	mangaCollection, err := h.App.GetRawMangaCollectionCtx(c.Request().Context(), bypassCache)
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, mangaCollection)
}

// HandleGetRawAnilistMangaCollectionTags
//
//	@summary returns the AniList tags for the user's raw manga collection.
//	@desc This runs a dedicated AniList tags query used by the lists page filters.
//	@route /api/v1/manga/anilist/collection/raw/tags [GET]
//	@returns anilist.MediaTagMap
func (h *Handler) HandleGetRawAnilistMangaCollectionTags(c echo.Context) error {
	h.App.OnRefreshAnilistCollectionFuncs().Set("HandleGetRawAnilistMangaCollectionTags", func() {
		h.mangaTagsCache.Store(nil)
	})

	if tags := h.mangaTagsCache.Load(); tags != nil {
		return httpx.Data(c, *tags)
	}

	userName := h.App.GetUsername()
	if userName == "" || h.App.GetUser().IsSimulated {
		return httpx.Data(c, anilist.MediaTagMap{})
	}

	ret, err := h.App.AnilistPlatformRef().Get().GetAnilistClient().MangaCollectionTags(c.Request().Context(), &userName)
	if err != nil {
		return httpx.Error(c, err)
	}

	tags := anilist.MediaTagMapFromMangaCollectionTags(ret)
	h.mangaTagsCache.Store(&tags)

	return httpx.Data(c, tags)
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// HandleGetMangaCollection
//
//	@summary returns the user's main manga collection.
//	@desc This is an object that contains all the user's manga entries in a structured format.
//	@route /api/v1/manga/collection [GET]
//	@returns manga.Collection
func (h *Handler) HandleGetMangaCollection(c echo.Context) error {

	animeCollection, err := h.App.GetMangaCollectionCtx(c.Request().Context(), false)
	if err != nil {
		return httpx.Error(c, err)
	}

	collection, err := manga.NewCollection(&manga.NewCollectionOptions{
		HookManager:     h.App.HookManager(),
		MangaCollection: animeCollection,
		PlatformRef:     h.App.AnilistPlatformRef(),
	})
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, collection)
}

// HandleGetMangaEntry
//
//	@summary returns a manga entry for the given AniList manga id.
//	@desc This is used by the manga media entry pages to get all the data about the anime. It includes metadata and AniList list data.
//	@route /api/v1/manga/entry/{id} [GET]
//	@param id - int - true - "AniList manga media ID"
//	@returns manga.Entry
func (h *Handler) HandleGetMangaEntry(c echo.Context) error {

	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return httpx.Error(c, err)
	}

	animeCollection, err := h.App.GetMangaCollectionCtx(c.Request().Context(), false)
	if err != nil {
		return httpx.Error(c, err)
	}

	entry, err := manga.NewEntry(c.Request().Context(), &manga.NewEntryOptions{
		HookManager:     h.App.HookManager(),
		MediaId:         id,
		Logger:          h.App.Logger(),
		FileCacher:      h.App.FileCacher(),
		PlatformRef:     h.App.AnilistPlatformRef(),
		MangaCollection: animeCollection,
	})
	if err != nil {
		return httpx.Error(c, err)
	}

	if entry != nil {
		h.baseMangaCache.SetT(entry.MediaId, entry.Media, 1*time.Hour)
	}

	return httpx.Data(c, entry)
}

// HandleGetMangaEntryDetails
//
//	@summary returns more details about an AniList manga entry.
//	@desc This fetches more fields omitted from the base queries.
//	@route /api/v1/manga/entry/{id}/details [GET]
//	@param id - int - true - "AniList manga media ID"
//	@returns anilist.MangaDetailsById_Media
func (h *Handler) HandleGetMangaEntryDetails(c echo.Context) error {

	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return httpx.Error(c, err)
	}

	if detailsMedia, found := h.mangaDetailsCache.Get(id); found {
		return httpx.Data(c, detailsMedia)
	}

	details, err := h.App.AnilistPlatformRef().Get().GetMangaDetails(c.Request().Context(), id)
	if err != nil {
		return httpx.Error(c, err)
	}

	h.mangaDetailsCache.SetT(id, details, 1*time.Hour)

	return httpx.Data(c, details)
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// HandleAnilistListManga
//
//	@summary returns a list of manga based on the search parameters.
//	@desc This is used by "Advanced Search" and search function.
//	@route /api/v1/manga/anilist/list [POST]
//	@returns anilist.ListManga
func (h *Handler) HandleAnilistListManga(c echo.Context) error {

	type body struct {
		Page                *int                   `json:"page,omitempty"`
		Search              *string                `json:"search,omitempty"`
		PerPage             *int                   `json:"perPage,omitempty"`
		Sort                []*anilist.MediaSort   `json:"sort,omitempty"`
		Status              []*anilist.MediaStatus `json:"status,omitempty"`
		Genres              []*string              `json:"genres,omitempty"`
		Tags                []*string              `json:"tags,omitempty"`
		AverageScoreGreater *int                   `json:"averageScore_greater,omitempty"`
		Year                *int                   `json:"year,omitempty"`
		CountryOfOrigin     *string                `json:"countryOfOrigin,omitempty"`
		IsAdult             *bool                  `json:"isAdult,omitempty"`
		Format              *anilist.MediaFormat   `json:"format,omitempty"`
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

	cacheKey := anilistapi.ListMangaCacheKey(
		p.Page,
		p.Search,
		p.PerPage,
		p.Sort,
		p.Status,
		p.Genres,
		p.Tags,
		p.AverageScoreGreater,
		nil,
		p.Year,
		p.Format,
		p.CountryOfOrigin,
		isAdult,
	)

	cached, ok := h.anilistListMangaCache.Get(cacheKey)
	if ok {
		return httpx.Data(c, cached)
	}

	ret, err := anilistapi.ListMangaM(
		h.App.AnilistPlatformRef().Get().GetAnilistClient(),
		p.Page,
		p.Search,
		p.PerPage,
		p.Sort,
		p.Status,
		p.Genres,
		p.Tags,
		p.AverageScoreGreater,
		p.Year,
		p.Format,
		p.CountryOfOrigin,
		isAdult,
		h.App.Logger(),
		h.App.GetUserAnilistToken(),
	)
	if err != nil {
		return httpx.Error(c, err)
	}

	if ret != nil {
		h.anilistListMangaCache.SetT(cacheKey, ret, time.Minute*10)
	}

	return httpx.Data(c, ret)
}

// HandleUpdateMangaProgress
//
//	@summary updates the progress of a manga entry.
//	@desc Note: MyAnimeList is not supported
//	@route /api/v1/manga/update-progress [POST]
//	@returns bool
func (h *Handler) HandleUpdateMangaProgress(c echo.Context) error {

	type body struct {
		MediaId       int `json:"mediaId"`
		MalId         int `json:"malId,omitempty"`
		ChapterNumber int `json:"chapterNumber"`
		TotalChapters int `json:"totalChapters"`
	}

	b := new(body)
	if err := c.Bind(b); err != nil {
		return httpx.Error(c, err)
	}

	// Update the progress on AniList
	err := h.App.AnilistPlatformRef().Get().UpdateEntryProgress(
		c.Request().Context(),
		b.MediaId,
		b.ChapterNumber,
		&b.TotalChapters,
	)
	if err != nil {
		return httpx.Error(c, err)
	}

	_, _ = h.App.RefreshMangaCollection() // Refresh the AniList collection

	return httpx.Data(c, true)
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
