package webapi

// The library's routes that moved from internal/handlers (refactor step S-19 (b)): the anime
// library collection, the schedule, the anime entries, the missing and upcoming episodes, the
// local files, the folder picker, opening a folder on the server's machine, the file caches and
// the watch history (continuity). Their paths, answers and file names (the web's endpoint
// groups) are the same. They are served by WebHandler, apart from the per-profile list routes of
// Handler, because the mobile server mounts them without building the library module.

import (
	"context"
	"seanime/internal/catalog/fillermanager"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	anime "seanime/internal/library/entries"
	"seanime/internal/library_explorer"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/extensions/contracts/hook"
	continuity "seanime/internal/modules/library/contracts/continuity"
	"seanime/internal/player"
	"seanime/internal/releases/localfile"
	"seanime/internal/torrentstream"
	"seanime/internal/user"
	"seanime/internal/util"
	"seanime/internal/util/filecache"
	"seanime/internal/util/result"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// WebApp is what the routes read from the legacy app (core.App) until its parts move into
// modules; internal/host passes an adapter (internal/host/legacyapp).
type WebApp interface {
	Database() *db.Database
	Logger() *zerolog.Logger
	Settings() *models.Settings
	TorrentstreamSettings() *models.TorrentstreamSettings
	DebridSettings() *models.DebridSettings
	// EffectiveSettings, EffectiveDebrid and EffectiveTorrentstream return the settings with the
	// viewer preferences of the profile in ctx (#101; the global values without a profile).
	EffectiveSettings(ctx context.Context, global *models.Settings) *models.Settings
	EffectiveDebrid(ctx context.Context, global *models.DebridSettings) *models.DebridSettings
	EffectiveTorrentstream(ctx context.Context, global *models.TorrentstreamSettings) *models.TorrentstreamSettings
	HookManager() hook.Manager
	FileCacher() *filecache.Cacher
	AnilistPlatformRef() *util.Ref[platform.Platform]
	MetadataProviderRef() *util.Ref[metadata_provider.Provider]
	FillerManager() *fillermanager.FillerManager
	GetUser() *user.User
	GetUserAnilistToken() string
	// The collection of the request's profile (or the server's account).
	GetAnimeCollectionCtx(ctx context.Context, bypassCache bool) (*anilist.AnimeCollection, error)
	RefreshAnimeCollectionCtx(ctx context.Context) (*anilist.AnimeCollection, error)
	AddOnRefreshAnilistCollectionFunc(key string, f func())
	// WithEpisodeAvailability adds the releases module's availability status to recent episodes.
	WithEpisodeAvailability(episodes []*anime.Episode) []*anime.Episode
	// LibrarySize is the library's total size; UpdateLibrarySize measures it again.
	LibrarySize() uint64
	UpdateLibrarySize(refreshAC bool)
	ContinuityManager() continuity.Manager
	// TorrentstreamRepository adds the streaming entries to the library collection;
	// MediastreamRepository is the transcoder (its video file cache).
	TorrentstreamRepository() *torrentstream.Repository
	MediastreamRepository() player.Transcoder
	LibraryExplorer() *library_explorer.LibraryExplorer
}

// WebSecurity is what the routes need from the security module's checks. A guard answers the
// request itself (403) and returns an error when it refuses it.
type WebSecurity interface {
	GuardStrictLocalOnlyAction(c echo.Context) error
	GuardStrictFilesystemPath(c echo.Context, path string) error
	GuardPrivilegedLocalExecution(c echo.Context) error
}

// WebDeps are what the routes need.
type WebDeps struct {
	App      WebApp
	Security WebSecurity
}

// WebHandler serves the library routes that moved from internal/handlers.
type WebHandler struct {
	App      WebApp
	Security WebSecurity

	// entriesSuggestionsCache are the suggestions for a folder of unmatched files.
	entriesSuggestionsCache *result.Cache[string, []*anilist.BaseAnime]
	// upcomingEpisodesCache are the upcoming episodes, per profile (profiles-hook).
	upcomingEpisodesCache *result.Map[int64, *anime.UpcomingEpisodes]
}

// NewWebHandler builds the handler.
func NewWebHandler(deps WebDeps) *WebHandler {
	return &WebHandler{
		App:                     deps.App,
		Security:                deps.Security,
		entriesSuggestionsCache: result.NewCache[string, []*anilist.BaseAnime](),
		upcomingEpisodesCache:   result.NewMap[int64, *anime.UpcomingEpisodes](),
	}
}

// Routes adds the library routes to the /api/v1 group, as internal/handlers/routes.go did.
func (h *WebHandler) Routes(v1 *echo.Group) {
	// The test dump (POST /test-dump) is parked with the local library scanner.

	v1.POST("/directory-selector", h.HandleDirectorySelector)

	v1.POST("/open-in-explorer", h.HandleOpenInExplorer)

	//
	// Library
	//

	v1Library := v1.Group("/library")

	// The local library scanner is parked: internal/parked/scanner mounts POST /library/scan,
	// GET /library/scan-summaries and POST /library/anime-entry/manual-match (501).

	v1Library.DELETE("/empty-directories", h.HandleRemoveEmptyDirectories)

	v1Library.GET("/local-files", h.HandleGetLocalFiles)
	v1Library.POST("/local-files", h.HandleLocalFileBulkAction)
	v1Library.PATCH("/local-files", h.HandleUpdateLocalFiles)
	v1Library.DELETE("/local-files", h.HandleDeleteLocalFiles)
	v1Library.GET("/local-files/dump", h.HandleDumpLocalFilesToFile)
	v1Library.POST("/local-files/import", h.HandleImportLocalFiles)
	v1Library.PATCH("/local-file", h.HandleUpdateLocalFileData)
	v1Library.PATCH("/local-files/super-update", h.HandleSuperUpdateLocalFiles)

	v1Library.GET("/collection", h.HandleGetLibraryCollection)
	v1Library.GET("/schedule", h.HandleGetAnimeCollectionSchedule)

	v1Library.GET("/missing-episodes", h.HandleGetMissingEpisodes)
	v1Library.GET("/upcoming-episodes", h.HandleGetUpcomingEpisodes)

	v1Library.GET("/anime-entry/:id", h.HandleGetAnimeEntry)
	v1Library.POST("/anime-entry/suggestions", h.HandleFetchAnimeEntrySuggestions)
	v1Library.PATCH("/anime-entry/bulk-action", h.HandleAnimeEntryBulkAction)
	v1Library.POST("/anime-entry/open-in-explorer", h.HandleOpenAnimeEntryInExplorer)
	v1Library.POST("/anime-entry/update-progress", h.HandleUpdateAnimeEntryProgress)
	v1Library.POST("/anime-entry/update-repeat", h.HandleUpdateAnimeEntryRepeat)
	v1Library.GET("/anime-entry/silence/:id", h.HandleGetAnimeEntrySilenceStatus)
	v1Library.POST("/anime-entry/silence", h.HandleToggleAnimeEntrySilenceStatus)

	v1Library.POST("/unknown-media", h.HandleAddUnknownMedia)

	// The library explorer is parked: internal/parked/libraryexplorer mounts its routes (501).

	//
	// File Cache
	//

	v1FileCache := v1.Group("/filecache")
	v1FileCache.GET("/total-size", h.HandleGetFileCacheTotalSize)
	v1FileCache.DELETE("/bucket", h.HandleRemoveFileCacheBucket)
	v1FileCache.GET("/mediastream/videofiles/total-size", h.HandleGetFileCacheMediastreamVideoFilesTotalSize)
	v1FileCache.DELETE("/mediastream/videofiles", h.HandleClearFileCacheMediastreamVideoFiles)

	//
	// Continuity
	//
	v1Continuity := v1.Group("/continuity")
	v1Continuity.PATCH("/item", h.HandleUpdateContinuityWatchHistoryItem)
	v1Continuity.GET("/item/:id", h.HandleGetContinuityWatchHistoryItem)
	v1Continuity.GET("/history", h.HandleGetContinuityWatchHistory)
	v1Continuity.GET("/episodes", h.HandleGetContinuityEpisodeProgressBatch)
	v1Continuity.GET("/episodes/:mediaId", h.HandleGetContinuityEpisodeProgress)
}

// AnimeEntry returns the anime entry of an anime with the given local files (what GET
// /library/anime-entry/:id builds), for the playlist routes.
func (h *WebHandler) AnimeEntry(c echo.Context, lfs []*localfile.LocalFile, mediaID int) (*anime.Entry, error) {
	return h.getAnimeEntry(c, lfs, mediaID)
}
