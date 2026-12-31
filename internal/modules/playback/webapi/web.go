package webapi

// The playback routes that moved from internal/handlers (refactor step S-19 (b)): the transcoder
// (mediastream.go), the video core (videocore.go), the playlists (playlist.go) and torrent
// streaming (torrentstream.go). Their paths, answers and file names (the web's endpoint groups)
// are the same. They are served by WebHandler, apart from the routes of Handler (the per-device
// manual tracking, the debrid stream, the direct stream), because the mobile server mounts them
// on the same terms as before.

import (
	"context"
	"errors"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/player"
	"seanime/internal/releases/localfile"
	"seanime/internal/torrents/torrent"
	"seanime/internal/torrentstream"
	"seanime/internal/util"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// errMissingMedia answers a torrent stream request that should name its anime but has no "media"
// (a hand-made request; the web and the TV always send it). It is the same error the debrid
// routes answer with (#209).
var errMissingMedia = errors.New("media is required: the request doesn't say which anime it is for")

// WebApp is what the routes read from the legacy app (core.App) until its parts move into
// modules; internal/host passes an adapter (internal/host/legacyapp).
type WebApp interface {
	Database() *db.Database
	Logger() *zerolog.Logger
	WSEventManager() *events.WSEventManager
	Settings() *models.Settings
	MediastreamSettings() *models.MediastreamSettings
	// InitOrRefreshMediastreamSettings and InitOrRefreshTorrentstreamSettings apply a save.
	InitOrRefreshMediastreamSettings()
	InitOrRefreshTorrentstreamSettings()
	MediastreamRepository() player.Transcoder
	VideoCore() player.VideoCore
	TorrentstreamRepository() *torrentstream.Repository
	TorrentRepository() *torrent.Repository
	MetadataProviderRef() *util.Ref[metadata_provider.Provider]
	// Playlists saves the playlists (nil: none, the mobile server).
	Playlists() anime.PlaylistStore
	GetAnimeCollectionCtx(ctx context.Context, bypassCache bool) (*anilist.AnimeCollection, error)
	// EffectiveTorrentstream returns the torrent streaming settings with the preferences of the
	// profile in ctx; SaveProfileTorrentstreamFromBody moves them out of a body to that profile
	// (#101: without a profile they may not change, profiles.ErrProfileRequired).
	EffectiveTorrentstream(ctx context.Context, global *models.TorrentstreamSettings) *models.TorrentstreamSettings
	SaveProfileTorrentstreamFromBody(ctx context.Context, prev, next *models.TorrentstreamSettings) error
}

// WebSecurity is what the routes need from the security module's checks. A guard answers the
// request itself (403) and returns an error when it refuses it.
type WebSecurity interface {
	GuardStrictFilesystemPath(c echo.Context, path string) error
	GuardStrictMediastreamRootMutation(c echo.Context, prev *models.MediastreamSettings, next *models.MediastreamSettings) error
	GuardStrictTorrentstreamRootMutation(c echo.Context, prev *models.TorrentstreamSettings, next *models.TorrentstreamSettings) error
	GuardPrivilegedMediastreamSettingsMutation(c echo.Context, prev *models.MediastreamSettings, next *models.MediastreamSettings) error
	GuardPrivilegedMediastream(c echo.Context, settings *models.MediastreamSettings) error
	GuardPrivilegedLocalExecution(c echo.Context) error
	GuardMediaConsumption(c echo.Context) error
	// RequestClientIDOr returns the request's client id, or the one the request claims when the
	// client identity middleware resolved none.
	RequestClientIDOr(c echo.Context, claimed string) string
}

// WebLibrary is what the playlist routes use of the library module's routes.
type WebLibrary interface {
	AnimeEntry(c echo.Context, lfs []*localfile.LocalFile, mediaID int) (*anime.Entry, error)
}

// WebCatalog is what the playlist routes use of the catalog module's routes.
type WebCatalog interface {
	AnimeEpisodeCollection(c echo.Context, mediaID int) (*anime.EpisodeCollection, error)
}

// WebDeps are what the routes need.
type WebDeps struct {
	App      WebApp
	Security WebSecurity
	Library  WebLibrary
	Catalog  WebCatalog
}

// WebHandler serves the playback routes that moved from internal/handlers.
type WebHandler struct {
	App      WebApp
	Security WebSecurity
	Library  WebLibrary
	Catalog  WebCatalog
}

// NewWebHandler builds the handler.
func NewWebHandler(deps WebDeps) *WebHandler {
	return &WebHandler{App: deps.App, Security: deps.Security, Library: deps.Library, Catalog: deps.Catalog}
}

// Routes adds the playback routes to the /api/v1 group, as internal/handlers/routes.go did.
func (h *WebHandler) Routes(v1 *echo.Group) {
	//
	// Playlists
	//

	v1.GET("/playlists", h.HandleGetPlaylists)
	v1.POST("/playlist", h.HandleCreatePlaylist)
	v1.PATCH("/playlist", h.HandleUpdatePlaylist)
	v1.DELETE("/playlist", h.HandleDeletePlaylist)
	v1.GET("/playlist/episodes/:id", h.HandleGetPlaylistEpisodes)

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
}
