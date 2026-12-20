// Package webapi keeps the routes of the manga reader, a parked feature (see ../README.md): chapters,
// pages, sources (mappings, preferences, source refresh), the latest chapter numbers and the
// server's chapter downloads. Every route answers 501 feature_parked. The handlers keep their
// names, @route comments and request bodies; manga.go joins the web's API_ENDPOINTS.MANGA group
// (the manga list and entry routes, which are AniList data, are the catalog module's webapi/manga.go)
// and manga_download.go keeps API_ENDPOINTS.MANGA_DOWNLOAD.
package webapi

import (
	hibikemanga "seanime/internal/modules/extensions/contracts/hibike/manga"
	"seanime/internal/parked/manga/contracts"
	"seanime/internal/parked/manga/contracts/downloader"
	"seanime/internal/parked/manga/models"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Feature is the name in the answer of every route.
const Feature = "Manga reader"

// Handler serves the parked routes.
type Handler struct{}

// NewHandler returns the parked routes' handlers.
func NewHandler() *Handler { return &Handler{} }

// The routes return or take these types (see their @returns and bodies).
var (
	_ []hibikemanga.SearchResult
	_ *contracts.ChapterContainer
	_ *downloader.DownloadID
	_ *models.ChapterDownloadQueueItem
)

// HandleGetMangaPreferences
//
//	@summary returns server-backed manga source preferences.
//	@route /api/v1/manga/preferences [GET]
//	@returns contracts.MangaPreferences
func (h *Handler) HandleGetMangaPreferences(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleImportMangaPreferences
//
//	@summary imports client manga preferences missing from the server.
//	@route /api/v1/manga/preferences/import [POST]
//	@returns contracts.MangaPreferences
func (h *Handler) HandleImportMangaPreferences(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandlePatchMangaPreference
//
//	@summary updates a manga source preference.
//	@route /api/v1/manga/preferences/{mediaId} [PATCH]
//	@returns contracts.MangaEntryPreference
func (h *Handler) HandlePatchMangaPreference(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleStartMangaSourceRefresh
//
//	@summary starts a background manga source refresh.
//	@route /api/v1/manga/source-refresh [POST]
//	@returns contracts.MangaSourceRefreshJob
func (h *Handler) HandleStartMangaSourceRefresh(c echo.Context) error {
	type body struct {
		Mode     contracts.MangaSourceRefreshMode `json:"mode"`
		MediaIds []int                            `json:"mediaIds,omitempty"`
	}
	return parking.Respond(c, Feature)
}

// HandleGetMangaSourceRefresh
//
//	@summary returns the client's active or latest manga source refresh.
//	@route /api/v1/manga/source-refresh [GET]
//	@returns contracts.MangaSourceRefreshJob
func (h *Handler) HandleGetMangaSourceRefresh(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleStopMangaSourceRefresh
//
//	@summary stops or dismisses the client's manga source refresh.
//	@route /api/v1/manga/source-refresh [DELETE]
//	@returns contracts.MangaSourceRefreshJob
func (h *Handler) HandleStopMangaSourceRefresh(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleGetMangaLatestChapterNumbersMap
//
//	@summary returns the latest chapter number for all manga entries.
//	@route /api/v1/manga/latest-chapter-numbers [GET]
//	@returns map[int][]contracts.MangaLatestChapterNumberItem
func (h *Handler) HandleGetMangaLatestChapterNumbersMap(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleRefetchMangaChapterContainers
//
//	@summary refetches the chapter containers for all manga entries previously cached.
//	@route /api/v1/manga/refetch-chapter-containers [POST]
//	@returns bool
func (h *Handler) HandleRefetchMangaChapterContainers(c echo.Context) error {
	type body struct {
		SelectedProviderMap map[int]string `json:"selectedProviderMap"`
	}
	return parking.Respond(c, Feature)
}

// HandleEmptyMangaEntryCache
//
//	@summary empties the cache for a manga entry.
//	@desc This will empty the cache for a manga entry (chapter lists and pages), allowing the client to fetch fresh data.
//	@desc HandleGetMangaEntryChapters should be called after this to fetch the new chapter list.
//	@desc Returns 'true' if the operation was successful.
//	@route /api/v1/manga/entry/cache [DELETE]
//	@returns bool
func (h *Handler) HandleEmptyMangaEntryCache(c echo.Context) error {
	type body struct {
		MediaId int `json:"mediaId"`
	}
	return parking.Respond(c, Feature)
}

// HandleGetMangaEntryChapters
//
//	@summary returns the chapters for a manga entry based on the provider.
//	@route /api/v1/manga/chapters [POST]
//	@returns contracts.ChapterContainer
func (h *Handler) HandleGetMangaEntryChapters(c echo.Context) error {
	type body struct {
		MediaId  int    `json:"mediaId"`
		Provider string `json:"provider"`
	}
	return parking.Respond(c, Feature)
}

// HandleGetMangaEntryPages
//
//	@summary returns the pages for a manga entry based on the provider and chapter id.
//	@desc This will return the pages for a manga chapter.
//	@desc If the app is offline and the chapter is not downloaded, it will return an error.
//	@desc If the app is online and the chapter is not downloaded, it will return the pages from the provider.
//	@desc If the chapter is downloaded, it will return the appropriate struct.
//	@desc If 'double page' is requested, it will fetch image sizes and include the dimensions in the response.
//	@route /api/v1/manga/pages [POST]
//	@returns contracts.PageContainer
func (h *Handler) HandleGetMangaEntryPages(c echo.Context) error {
	type body struct {
		MediaId    int    `json:"mediaId"`
		Provider   string `json:"provider"`
		ChapterId  string `json:"chapterId"`
		DoublePage bool   `json:"doublePage"`
	}
	return parking.Respond(c, Feature)
}

// HandleGetMangaEntryDownloadedChapters
//
//	@summary returns all download chapters for a manga entry,
//	@route /api/v1/manga/downloaded-chapters/{id} [GET]
//	@param id - int - true - "AniList manga media ID"
//	@returns []contracts.ChapterContainer
func (h *Handler) HandleGetMangaEntryDownloadedChapters(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleMangaManualSearch
//
//	@summary returns search results for a manual search.
//	@desc Returns search results for a manual search.
//	@route /api/v1/manga/search [POST]
//	@returns []hibikemanga.SearchResult
func (h *Handler) HandleMangaManualSearch(c echo.Context) error {
	type body struct {
		Provider string `json:"provider"`
		Query    string `json:"query"`
	}
	return parking.Respond(c, Feature)
}

// HandlePreviewMangaMapping
//
//	@summary returns a chapter summary for a manual manga mapping.
//	@route /api/v1/manga/manual-mapping/preview [POST]
//	@returns contracts.MappingPreview
func (h *Handler) HandlePreviewMangaMapping(c echo.Context) error {
	type body struct {
		Provider string `json:"provider"`
		MangaId  string `json:"mangaId"`
	}
	return parking.Respond(c, Feature)
}

// HandleMangaManualMapping
//
//	@summary manually maps a manga entry to a manga ID from the provider.
//	@desc This is used to manually map a manga entry to a manga ID from the provider.
//	@desc The client should re-fetch the chapter container after this.
//	@route /api/v1/manga/manual-mapping [POST]
//	@returns bool
func (h *Handler) HandleMangaManualMapping(c echo.Context) error {
	type body struct {
		Provider string `json:"provider"`
		MediaId  int    `json:"mediaId"`
		MangaId  string `json:"mangaId"`
	}
	return parking.Respond(c, Feature)
}

// HandleGetMangaMapping
//
//	@summary returns the mapping for a manga entry.
//	@desc This is used to get the mapping for a manga entry.
//	@desc An empty string is returned if there's no manual mapping. If there is, the manga ID will be returned.
//	@route /api/v1/manga/get-mapping [POST]
//	@returns contracts.MappingResponse
func (h *Handler) HandleGetMangaMapping(c echo.Context) error {
	type body struct {
		Provider string `json:"provider"`
		MediaId  int    `json:"mediaId"`
	}
	return parking.Respond(c, Feature)
}

// HandleRemoveMangaMapping
//
//	@summary removes the mapping for a manga entry.
//	@desc This is used to remove the mapping for a manga entry.
//	@desc The client should re-fetch the chapter container after this.
//	@route /api/v1/manga/remove-mapping [POST]
//	@returns bool
func (h *Handler) HandleRemoveMangaMapping(c echo.Context) error {
	type body struct {
		Provider string `json:"provider"`
		MediaId  int    `json:"mediaId"`
	}
	return parking.Respond(c, Feature)
}

// HandleGetLocalMangaPage
//
//	@summary returns a local manga page.
//	@route /api/v1/manga/local-page/{path} [GET]
//	@returns contracts.PageContainer
func (h *Handler) HandleGetLocalMangaPage(c echo.Context) error {
	return parking.Respond(c, Feature)
}
