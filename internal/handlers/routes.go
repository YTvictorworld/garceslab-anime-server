package handlers

import (
	"errors"
	"net/http"
	"path/filepath"
	"seanime/internal/core"
	util "seanime/internal/util/proxies"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/rs/zerolog"
	"github.com/ziflex/lecho/v3"
)

type Handler struct {
	App *core.App
	// profileHooks are the profiles module's hooks (ModuleRoutes.ProfileHooks).
	profileHooks ProfileHooks
	// catalog is the catalog module's routes (ModuleRoutes.Catalog).
	catalog Catalog
	// security is the security module's checks (ModuleRoutes.Security).
	security Security
}

// ModuleRoutes are what internal/host adds to the legacy routes (refactor steps S-06, S-12).
type ModuleRoutes struct {
	// V1 adds the modules' routes (internal/modules/<m>) to the /api/v1 group, with the same
	// middleware (server password, profiles, features) as the legacy routes.
	V1 func(v1 *echo.Group)
	// Root adds the modules' routes outside /api (the profile avatar images).
	Root func(e *echo.Echo)
	// Profiles is the profiles module's middleware: it resolves the profile of each request on
	// /events and, right after the server password check, on every /api/v1 route. nil: the
	// server has no profiles (mobile/).
	Profiles echo.MiddlewareFunc
	// Events is the event websocket's handler (the system module's, refactor step S-19 (b)),
	// mounted on /events behind the profiles middleware. nil: no /events route.
	Events echo.HandlerFunc
	// Security is the security module's checks: the server-wide middleware (the trusted local
	// boundary, CORS, the client identity, the server password and features checks) and the
	// legacy routes' guards (refactor step S-19 (b)). Required.
	Security Security
	// ProfileHooks are the profiles module's hooks (the per-profile torrent auto-select of the
	// legacy routes, refactor step S-19 (b)). Required.
	ProfileHooks ProfileHooks
	// Catalog is the catalog module's routes (the anime episode collection of the playlist
	// routes). Required.
	Catalog Catalog
}

func InitRoutesWithModules(app *core.App, e *echo.Echo, mods ModuleRoutes) {
	// Garceslab Anime refactor S-06: InitRoutes plus, at the end, the modules' routes. internal/host
	// passes them (internal/modules/<m>); they get the same /api/v1 group with the same
	// middleware (server password, profiles, features) as the routes below.
	h := &Handler{App: app, security: mods.Security, profileHooks: mods.ProfileHooks, catalog: mods.Catalog}
	profilesMiddleware := mods.Profiles
	if profilesMiddleware == nil {
		profilesMiddleware = func(next echo.HandlerFunc) echo.HandlerFunc { return next }
	}

	// The security module's server-wide middleware (refactor step S-19 (b)), in the same order
	// as before: the trusted local boundary and CORS here, the client identity after the
	// recovery middleware.
	sec := mods.Security
	e.Use(sec.TrustedLocalRequestMiddleware)

	// CORS middleware
	e.Use(sec.CORS())

	lechoLogger := lecho.From(*app.Logger)

	urisToSkip := []string{
		"/internal/metrics",
		"/_next",
		"/icons",
		"/events",
		"/api/v1/image-proxy",
		"/api/v1/mediastream/transcode/",
		"/api/v1/torrent-client/list",
		"/api/v1/proxy",
		"/api/v1/directstream/stream",
	}

	// Logging middleware
	e.Use(lecho.Middleware(lecho.Config{
		Logger: lechoLogger,
		Skipper: func(c echo.Context) bool {
			path := c.Request().URL.RequestURI()
			if filepath.Ext(c.Request().URL.Path) == ".txt" ||
				filepath.Ext(c.Request().URL.Path) == ".png" ||
				filepath.Ext(c.Request().URL.Path) == ".ico" {
				return true
			}
			for _, uri := range urisToSkip {
				if uri == path || strings.HasPrefix(path, uri) {
					return true
				}
			}
			return false
		},
		Enricher: func(c echo.Context, logger zerolog.Context) zerolog.Context {
			// Add which file the request came from
			return logger.Str("file", c.Path())
		},
	}))

	// Recovery middleware
	e.Use(middleware.Recover())

	// Client ID middleware
	e.Use(sec.ClientIdentityMiddleware)

	e.Use(headMethodMiddleware)

	if mods.Events != nil {
		e.GET("/events", mods.Events, profilesMiddleware) // profiles-hook: ?profile= on the websocket
	}

	v1 := e.Group("/api").Group("/v1")

	//
	// Auth middleware
	//
	v1.Use(sec.OptionalAuthMiddleware)
	v1.Use(profilesMiddleware) // profiles-hook: resolve the request's profile after the server password check
	v1.Use(sec.FeaturesMiddleware)

	imageProxy := &util.ImageProxy{}
	v1.GET("/image-proxy", imageProxy.ProxyImage)

	// The status, the logs, the memory profiles, the announcements, the API docs, the video proxy,
	// the app updates and the torrent file download are the system module's routes
	// (internal/modules/system, refactor step S-19 (b)).
	// Garceslab Anime: the profile routes are the profiles module's (internal/modules/profiles).
	// Garceslab Anime: the TV app updates are the tvupdates module's routes (internal/modules/tvupdates).

	// The AniList login and logout are the security module's routes (S-19 (b)).

	// The settings and the theme are the settings module's routes (S-19 (b)).

	// Other
	// The test dump (POST /test-dump) is parked with the local library scanner.

	v1.POST("/directory-selector", h.HandleDirectorySelector)

	v1.POST("/open-in-explorer", h.HandleOpenInExplorer)

	// The desktop media players are parked: internal/parked/mediaplayers mounts /media-player/start (501).

	// The AniList, MyAnimeList, metadata, manga list, custom source and anime episode collection
	// routes are the catalog module's (S-19 (b)).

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
	// Torrent / Torrent Client
	//

	v1.POST("/torrent/search", h.HandleSearchTorrent)
	// The torrent clients are parked: internal/parked/torrentclients mounts the /torrent-client
	// routes (501).

	//
	// Auto Select
	//

	v1.GET("/auto-select/profile", h.HandleGetAutoSelectProfile)
	v1.POST("/auto-select/profile", h.HandleSaveAutoSelectProfile)
	v1.DELETE("/auto-select/profile", h.HandleDeleteAutoSelectProfile)

	//
	// Playback Manager
	//

	// The desktop playback manager is parked: internal/parked/mediaplayers mounts play, play-random,
	// next-episode, autoplay-next-episode and the playlist routes (501). The TV's direct play keeps
	// sync-current-progress and manual-tracking/{start,cancel} (per-device tracking): the playback
	// module mounts them (internal/modules/playback/webapi, refactor step S-15 (c)); without a
	// viewer session they answer 501 too (the old global manual tracking is parked).

	//
	// Playlists
	//

	v1.GET("/playlists", h.HandleGetPlaylists)
	v1.POST("/playlist", h.HandleCreatePlaylist)
	v1.PATCH("/playlist", h.HandleUpdatePlaylist)
	v1.DELETE("/playlist", h.HandleDeletePlaylist)
	v1.GET("/playlist/episodes/:id", h.HandleGetPlaylistEpisodes)

	//
	// Onlinestream
	//

	// Online streaming is parked: internal/parked/onlinestream mounts its routes.

	//
	// File Cache
	//

	v1FileCache := v1.Group("/filecache")
	v1FileCache.GET("/total-size", h.HandleGetFileCacheTotalSize)
	v1FileCache.DELETE("/bucket", h.HandleRemoveFileCacheBucket)
	v1FileCache.GET("/mediastream/videofiles/total-size", h.HandleGetFileCacheMediastreamVideoFilesTotalSize)
	v1FileCache.DELETE("/mediastream/videofiles", h.HandleClearFileCacheMediastreamVideoFiles)

	// Discord rich presence is parked: internal/parked/discord mounts its routes (501).

	//
	// Media Stream
	//
	v1.GET("/mediastream/settings", h.HandleGetMediastreamSettings)
	v1.PATCH("/mediastream/settings", h.HandleSaveMediastreamSettings)
	v1.POST("/mediastream/request", h.HandleRequestMediastreamMediaContainer)
	v1.POST("/mediastream/preload", h.HandlePreloadMediastreamMediaContainer)
	// Transcode
	v1.POST("/mediastream/shutdown-transcode", h.HandleMediastreamShutdownTranscodeStream)
	v1.GET("/mediastream/transcode/*", h.HandleMediastreamTranscode)
	v1.GET("/mediastream/subs/*", h.HandleMediastreamGetSubtitles)
	v1.GET("/mediastream/att/*", h.HandleMediastreamGetAttachments)
	v1.GET("/mediastream/direct", h.HandleMediastreamDirectPlay)
	v1.HEAD("/mediastream/direct", h.HandleMediastreamDirectPlay)
	v1.GET("/mediastream/file", h.HandleMediastreamFile)
	v1.GET("/mediastream/local-subtitles", h.HandleMediastreamLocalSubtitles)

	//
	// Direct Stream
	//
	// The direct stream routes are the playback module's (S-15 (d)), mounted by host.

	//
	// VideoCore
	//
	v1.GET("/videocore/insight/character/:malId", h.HandleVideoCoreInSightGetCharacterDetails)
	v1.POST("/videocore/screenshot", h.HandleVideoCoreSaveScreenshot)

	//
	// Torrent stream
	//
	v1.GET("/torrentstream/settings", h.HandleGetTorrentstreamSettings)
	v1.PATCH("/torrentstream/settings", h.HandleSaveTorrentstreamSettings)
	v1.POST("/torrentstream/start", h.HandleTorrentstreamStartStream)
	v1.POST("/torrentstream/stop", h.HandleTorrentstreamStopStream)
	v1.POST("/torrentstream/drop", h.HandleTorrentstreamDropTorrent)
	v1.POST("/torrentstream/torrent-file-previews", h.HandleGetTorrentstreamTorrentFilePreviews)
	v1.POST("/torrentstream/batch-history", h.HandleGetTorrentstreamBatchHistory)
	v1.POST("/torrentstream/batch-history/delete", h.HandleDeleteTorrentstreamBatchHistory)
	v1.GET("/torrentstream/stream/*", h.HandleTorrentstreamServeStream)

	//
	// Extensions
	//

	// The extension routes are the extensions module's (internal/modules/extensions/webapi,
	// refactor step S-18b); the parked extension playground mounts /extensions/playground/run.

	//
	// Continuity
	//
	v1Continuity := v1.Group("/continuity")
	v1Continuity.PATCH("/item", h.HandleUpdateContinuityWatchHistoryItem)
	v1Continuity.GET("/item/:id", h.HandleGetContinuityWatchHistoryItem)
	v1Continuity.GET("/history", h.HandleGetContinuityWatchHistory)

	//
	// Sync
	//
	// Offline mode is parked: internal/parked/offline mounts the /local routes (501).

	//
	// Debrid
	//

	v1.GET("/debrid/settings", h.HandleGetDebridSettings)
	v1.PATCH("/debrid/settings", h.HandleSaveDebridSettings)
	v1.GET("/debrid/dummy/settings", h.HandleGetDummyDebridSettings)
	v1.PATCH("/debrid/dummy/settings", h.HandleSaveDummyDebridSettings)
	v1.POST("/debrid/torrents", h.HandleDebridAddTorrents)
	v1.POST("/debrid/torrents/download", h.HandleDebridDownloadTorrent)
	v1.POST("/debrid/torrents/cancel", h.HandleDebridCancelDownload)
	v1.DELETE("/debrid/torrent", h.HandleDebridDeleteTorrent)
	v1.GET("/debrid/torrents", h.HandleDebridGetTorrents)
	v1.POST("/debrid/torrents/info", h.HandleDebridGetTorrentInfo)
	v1.POST("/debrid/torrents/file-previews", h.HandleDebridGetTorrentFilePreviews)
	// The debrid stream start and cancel are the playback module's (S-15 (d)), mounted by host.

	// Issue reports are parked: internal/parked/report mounts their routes (501).

	// Nakama is parked (internal/parked/nakama, refactor step S-16c): internal/host mounts its
	// routes, which answer 501 feature_parked.

	if mods.V1 != nil {
		mods.V1(v1)
	}
	if mods.Root != nil {
		mods.Root(e)
	}
}

func (h *Handler) JSON(c echo.Context, code int, i interface{}) error {
	return c.JSON(code, i)
}

func (h *Handler) RespondWithData(c echo.Context, data interface{}) error {
	return c.JSON(200, NewDataResponse(data))
}

func (h *Handler) RespondWithError(c echo.Context, err error) error {
	return c.JSON(statusCodeForError(err), NewErrorResponse(err))
}

func (h *Handler) RespondWithStatusError(c echo.Context, code int, err error) error {
	return c.JSON(code, NewErrorResponse(err))
}

func statusCodeForError(err error) int {
	if err == nil {
		return http.StatusInternalServerError
	}

	if echoErr, ok := errors.AsType[*echo.HTTPError](err); ok && echoErr.Code >= 400 && echoErr.Code < 600 {
		return echoErr.Code
	}

	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return http.StatusRequestEntityTooLarge
	}

	if strings.EqualFold(strings.TrimSpace(err.Error()), "UNAUTHENTICATED") {
		return http.StatusUnauthorized
	}

	return http.StatusInternalServerError
}

func headMethodMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		// Skip stream routes
		if strings.Contains(c.Request().URL.Path, "/directstream/stream") ||
			strings.Contains(c.Request().URL.Path, "/nakama") {
			return next(c)
		}

		if c.Request().Method == http.MethodHead {
			// Set the method to GET temporarily to reuse the handler
			c.Request().Method = http.MethodGet

			defer func() {
				c.Request().Method = http.MethodHead
			}() // Restore method after

			// Call the next handler and then clear the response body
			if err := next(c); err != nil {
				if err.Error() == echo.ErrMethodNotAllowed.Error() {
					return c.NoContent(http.StatusOK)
				}

				return err
			}
		}

		return next(c)
	}
}
