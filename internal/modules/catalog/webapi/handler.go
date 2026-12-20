// Package webapi has the catalog module's routes (refactor step S-19 (b)): the AniList anime and
// manga collections, lists, details and list entries, the AniList cache layer, MyAnimeList, the
// metadata (filler data, the media parent), the custom sources' lists and the anime episode
// collection. They moved here from internal/handlers; their paths, answers and file names (the
// web's endpoint groups) are the same.
package webapi

import (
	"context"
	"seanime/internal/catalog/anilistcache"
	"seanime/internal/catalog/fillermanager"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/torrentstream"
	"seanime/internal/user"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"seanime/internal/util/result"
	"sync/atomic"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// App is what the routes read from the legacy app (core.App) until its parts move into modules;
// internal/host passes an adapter (internal/host/legacyapp).
type App interface {
	Database() *db.Database
	Logger() *zerolog.Logger
	Settings() *models.Settings
	HookManager() hook.Manager
	FileCacher() *filecache.Cacher
	// The AniList platform and account in use (they change with the AniList login).
	AnilistPlatformRef() *util.Ref[platform.Platform]
	AnilistHealth() *anilistcache.Health
	GetUser() *user.User
	GetUsername() string
	GetUserAnilistToken() string
	// The collections of the request's profile (or the server's account).
	GetAnimeCollectionCtx(ctx context.Context, bypassCache bool) (*anilist.AnimeCollection, error)
	GetRawAnimeCollectionCtx(ctx context.Context, bypassCache bool) (*anilist.AnimeCollection, error)
	GetMangaCollectionCtx(ctx context.Context, bypassCache bool) (*anilist.MangaCollection, error)
	GetRawMangaCollectionCtx(ctx context.Context, bypassCache bool) (*anilist.MangaCollection, error)
	RefreshAnimeCollectionCtx(ctx context.Context) (*anilist.AnimeCollection, error)
	RefreshMangaCollection() (*anilist.MangaCollection, error)
	// The callbacks an AniList collection refresh runs (the routes' caches clear themselves).
	OnRefreshAnilistCollectionFuncs() *result.Map[string, func()]
	AddOnRefreshAnilistCollectionFunc(key string, f func())
	MetadataProviderRef() *util.Ref[metadata_provider.Provider]
	FillerManager() *fillermanager.FillerManager
	ExtensionRepository() extension.Repository
	// TorrentstreamRepository reads an anime's media info and metadata (the episode collection).
	TorrentstreamRepository() *torrentstream.Repository
}

// Deps are what the routes need.
type Deps struct {
	App App
}

// Handler serves the catalog routes.
type Handler struct {
	App App

	// The caches of the AniList answers (some per profile), kept between requests. The tag lists
	// are read and written by concurrent requests while an AniList refresh clears them.
	tagsCache                   atomic.Pointer[anilist.MediaTagMap]
	mangaTagsCache              atomic.Pointer[anilist.MediaTagMap]
	detailsCache                *result.Cache[int, *anilist.AnimeDetailsById_Media]
	studioDetailsMap            *result.Map[int, *anilist.StudioDetails]
	anilistListAnimeCache       *result.Cache[string, *anilist.ListAnime]
	anilistListRecentAnimeCache *result.Cache[string, *anilist.ListRecentAnime] // holds 1 value
	anilistMissedSequelsCache   *result.Cache[int64, []*anilist.BaseAnime]      // profiles-hook: per profile
	anilistStatsCache           *result.Cache[int64, *anilist.Stats]            // profiles-hook: per profile
	baseMangaCache              *result.Cache[int, *anilist.BaseManga]
	mangaDetailsCache           *result.Cache[int, *anilist.MangaDetailsById_Media]
	anilistListMangaCache       *result.Cache[string, *anilist.ListManga]
}

// NewHandler builds the handler.
func NewHandler(deps Deps) *Handler {
	return &Handler{
		App:                         deps.App,
		detailsCache:                result.NewCache[int, *anilist.AnimeDetailsById_Media](),
		studioDetailsMap:            result.NewMap[int, *anilist.StudioDetails](),
		anilistListAnimeCache:       result.NewCache[string, *anilist.ListAnime](),
		anilistListRecentAnimeCache: result.NewCache[string, *anilist.ListRecentAnime](),
		anilistMissedSequelsCache:   result.NewCache[int64, []*anilist.BaseAnime](),
		anilistStatsCache:           result.NewCache[int64, *anilist.Stats](),
		baseMangaCache:              result.NewCache[int, *anilist.BaseManga](),
		mangaDetailsCache:           result.NewCache[int, *anilist.MangaDetailsById_Media](),
		anilistListMangaCache:       result.NewCache[string, *anilist.ListManga](),
	}
}

// Routes adds the catalog routes to the /api/v1 group, as internal/handlers/routes.go did.
func (h *Handler) Routes(v1 *echo.Group) {
	//
	// AniList
	//

	v1Anilist := v1.Group("/anilist")

	v1Anilist.GET("/collection", h.HandleGetAnimeCollection)
	v1Anilist.POST("/collection", h.HandleGetAnimeCollection)

	v1Anilist.GET("/collection/raw", h.HandleGetRawAnimeCollection)
	v1Anilist.POST("/collection/raw", h.HandleGetRawAnimeCollection)
	v1Anilist.GET("/collection/raw/tags", h.HandleGetRawAnimeCollectionTags)

	v1Anilist.GET("/media-details/:id", h.HandleGetAnilistAnimeDetails)

	v1Anilist.GET("/studio-details/:id", h.HandleGetAnilistStudioDetails)

	v1Anilist.POST("/list-entry", h.HandleEditAnilistListEntry)

	v1Anilist.DELETE("/list-entry", h.HandleDeleteAnilistListEntry)

	v1Anilist.POST("/list-anime", h.HandleAnilistListAnime)

	v1Anilist.POST("/list-recent-anime", h.HandleAnilistListRecentAiringAnime)

	// Garceslab Anime: prefix suggestions from the local title index are the titleindex module's
	// route, GET /search/suggest (internal/modules/titleindex; public, like list-anime).

	v1Anilist.GET("/list-missed-sequels", h.HandleAnilistListMissedSequels)

	v1Anilist.GET("/stats", h.HandleGetAniListStats)

	v1Anilist.GET("/cache-layer/status", h.HandleGetAnilistCacheLayerStatus)

	v1Anilist.POST("/cache-layer/status", h.HandleToggleAnilistCacheLayerStatus)

	//
	// MAL
	//

	v1.POST("/mal/auth", h.HandleMALAuth)

	v1.POST("/mal/logout", h.HandleMALLogout)

	//
	// Anime
	//
	v1.GET("/anime/episode-collection/:id", h.HandleGetAnimeEpisodeCollection)
	// Garceslab Anime: GET /anime/episode-tags/:id is the episodetags module's (S-08)

	//
	// Metadata Provider
	//

	v1.POST("/metadata-provider/filler", h.HandlePopulateFillerData)
	v1.DELETE("/metadata-provider/filler", h.HandleRemoveFillerData)
	v1.GET("/metadata/parent/:id", h.HandleGetMediaMetadataParent)
	v1.POST("/metadata/parent", h.HandleSaveMediaMetadataParent)
	v1.DELETE("/metadata/parent", h.HandleDeleteMediaMetadataParent)

	//
	// Manga
	//

	v1Manga := v1.Group("/manga")
	v1Manga.POST("/anilist/collection", h.HandleGetAnilistMangaCollection)
	v1Manga.GET("/anilist/collection/raw", h.HandleGetRawAnilistMangaCollection)
	v1Manga.POST("/anilist/collection/raw", h.HandleGetRawAnilistMangaCollection)
	v1Manga.GET("/anilist/collection/raw/tags", h.HandleGetRawAnilistMangaCollectionTags)
	v1Manga.POST("/anilist/list", h.HandleAnilistListManga)
	v1Manga.GET("/collection", h.HandleGetMangaCollection)
	v1Manga.GET("/entry/:id", h.HandleGetMangaEntry)
	v1Manga.GET("/entry/:id/details", h.HandleGetMangaEntryDetails)
	v1Manga.POST("/update-progress", h.HandleUpdateMangaProgress)
	// The manga reader (chapters, pages, sources, downloads) is parked: internal/parked/manga mounts
	// its routes (501). The manga list and entry routes above are AniList data and stay.

	//
	// Custom Source
	//
	v1CustomSource := v1.Group("/custom-source")
	v1CustomSource.POST("/provider/list/anime", h.HandleCustomSourceListAnime)
	v1CustomSource.POST("/provider/list/manga", h.HandleCustomSourceListManga)
}

// AnimeEpisodeCollection returns the episode collection of an anime (what GET
// /anime/episode-collection/:id answers), for the playlist routes.
func (h *Handler) AnimeEpisodeCollection(c echo.Context, mediaID int) (*anime.EpisodeCollection, error) {
	return h.getAnimeEpisodeCollection(c, mediaID)
}
