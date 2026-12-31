package webapi

import (
	"errors"
	"net/http"
	"os"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	playback "seanime/internal/modules/playback/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	profilesettings "seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/shared/httpx"
	"seanime/internal/shared/logging"
	"seanime/internal/shared/parking"
	"seanime/internal/torrentstream"
	"seanime/internal/util"

	"github.com/labstack/echo/v4"
)

// HandleGetTorrentstreamSettings
//
//	@summary get torrentstream settings.
//	@desc This returns the torrentstream settings.
//	@returns models.TorrentstreamSettings
//	@route /api/v1/torrentstream/settings [GET]
func (h *WebHandler) HandleGetTorrentstreamSettings(c echo.Context) error {
	torrentstreamSettings, found := h.App.Database().GetTorrentstreamSettings()
	if !found {
		return httpx.Error(c, errors.New("torrent streaming settings not found"))
	}

	// #101: auto-select, the preferred resolution and "include in library" are the profile's.
	return httpx.Data(c, h.App.EffectiveTorrentstream(c.Request().Context(), torrentstreamSettings))
}

// HandleSaveTorrentstreamSettings
//
//	@summary save torrentstream settings.
//	@desc This saves the torrentstream settings.
//	@desc The client should refetch the server status.
//	@returns models.TorrentstreamSettings
//	@route /api/v1/torrentstream/settings [PATCH]
func (h *WebHandler) HandleSaveTorrentstreamSettings(c echo.Context) error {

	type body struct {
		Settings models.TorrentstreamSettings `json:"settings"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	prevSettings, _ := h.App.Database().GetTorrentstreamSettings()
	if err := h.Security.GuardStrictTorrentstreamRootMutation(c, prevSettings, &b.Settings); err != nil {
		return err
	}

	// Validate the download directory
	if b.Settings.DownloadDir != "" {
		dir, err := os.Stat(util.ResolvePhysicalPath(b.Settings.DownloadDir))
		if err != nil {
			h.App.Logger().Error().Err(err).Msgf("torrentstream: Download directory %s does not exist", b.Settings.DownloadDir)
			h.App.WSEventManager().SendEvent(events.ErrorToast, "Download directory does not exist")
			b.Settings.DownloadDir = ""
		}
		if !dir.IsDir() {
			h.App.Logger().Error().Msgf("torrentstream: Download directory %s is not a directory", b.Settings.DownloadDir)
			h.App.WSEventManager().SendEvent(events.ErrorToast, "Download directory is not a directory")
			b.Settings.DownloadDir = ""
		}
	}

	// #101: the profile's preferences go to the request's profile; the global values stay.
	ctx := c.Request().Context()
	if err := h.App.SaveProfileTorrentstreamFromBody(ctx, prevSettings, &b.Settings); err != nil {
		switch {
		case errors.Is(err, profiles.ErrProfileRequired):
			return httpx.StatusError(c, http.StatusForbidden, err)
		case errors.Is(err, profilesettings.ErrInvalidSetting):
			return httpx.StatusError(c, http.StatusBadRequest, err)
		}
		return httpx.Error(c, err)
	}

	settings, err := h.App.Database().UpsertTorrentstreamSettings(&b.Settings)
	if err != nil {
		return httpx.Error(c, err)
	}

	h.App.InitOrRefreshTorrentstreamSettings()

	return httpx.Data(c, h.App.EffectiveTorrentstream(ctx, settings))
}

// HandleGetTorrentstreamTorrentFilePreviews
//
//	@summary get list of torrent files from a batch
//	@desc This returns a list of file previews from the torrent
//	@desc A failure answers 500 with "errorCode": FILE_LIST_PENDING (the peers didn't send the file list in time), TORRENT_ERROR or INVALID_TORRENT, and "retryable".
//	@returns []torrentstream.FilePreview
//	@route /api/v1/torrentstream/torrent-file-previews [POST]
func (h *WebHandler) HandleGetTorrentstreamTorrentFilePreviews(c echo.Context) error {
	type body struct {
		Torrent       *hibiketorrent.AnimeTorrent `json:"torrent"`
		EpisodeNumber int                         `json:"episodeNumber"`
		Media         *anilist.BaseAnime          `json:"media"`
	}
	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if b.Media == nil { // #209: was a nil dereference and a 500
		return httpx.StatusError(c, http.StatusBadRequest, errMissingMedia)
	}

	magnet, err := h.App.TorrentRepository().ResolveMagnetLink(b.Torrent)
	if err != nil {
		// #151: an invalid release (INVALID_TORRENT); #278: no tracker passkey
		return httpx.Error(c, playback.InvalidTorrentError(logging.ClientError(err).Error(), err)) // #363: no extension dump
	}

	// Get the media metadata
	animeMetadata, _ := h.App.MetadataProviderRef().Get().GetAnimeMetadata(metadata.AnilistPlatform, b.Media.ID)
	absoluteOffset := 0
	if animeMetadata != nil {
		absoluteOffset = animeMetadata.GetOffset()
	}

	files, err := h.App.TorrentstreamRepository().GetTorrentFilePreviewsFromManualSelection(&torrentstream.GetTorrentFilePreviewsOptions{
		Torrent:        b.Torrent,
		Magnet:         magnet,
		EpisodeNumber:  b.EpisodeNumber,
		AbsoluteOffset: absoluteOffset,
		Media:          b.Media,
	})
	if err != nil {
		// #151: with its reason ("errorCode", playback.FilePreviewsError), redacted
		return httpx.Error(c, logging.RedactError(err))
	}

	return httpx.Data(c, files)
}

// HandleTorrentstreamStartStream
//
//	@summary starts a torrent stream.
//	@desc This starts the entire streaming process.
//	@returns bool
//	@route /api/v1/torrentstream/start [POST]
func (h *WebHandler) HandleTorrentstreamStartStream(c echo.Context) error {

	type body struct {
		MediaId           int                              `json:"mediaId"`
		EpisodeNumber     int                              `json:"episodeNumber"`
		AniDBEpisode      string                           `json:"aniDBEpisode"`
		AutoSelect        bool                             `json:"autoSelect"`
		Torrent           *hibiketorrent.AnimeTorrent      `json:"torrent,omitempty"` // Nil if autoSelect is true
		FileIndex         *int                             `json:"fileIndex,omitempty"`
		PlaybackType      torrentstream.PlaybackType       `json:"playbackType"` // "default" or "externalPlayerLink"
		ClientId          string                           `json:"clientId"`
		BatchEpisodeFiles *hibiketorrent.BatchEpisodeFiles `json:"batchEpisodeFiles,omitempty"`
		// Preload is true if the stream should only be prepared.
		Preload bool `json:"preload,omitempty"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	// The desktop media player is parked: refuse before selecting the torrent and starting the
	// download, instead of failing once the stream is ready.
	if b.PlaybackType == torrentstream.PlaybackTypeExternal {
		return parking.Respond(c, desktopMediaPlayersFeature)
	}

	b.ClientId = h.Security.RequestClientIDOr(c, b.ClientId)

	userAgent := c.Request().Header.Get("User-Agent")

	opts := &torrentstream.StartStreamOptions{
		MediaId:           b.MediaId,
		EpisodeNumber:     b.EpisodeNumber,
		AniDBEpisode:      b.AniDBEpisode,
		AutoSelect:        b.AutoSelect,
		Torrent:           b.Torrent,
		FileIndex:         b.FileIndex,
		UserAgent:         userAgent,
		ClientId:          b.ClientId,
		PlaybackType:      b.PlaybackType,
		BatchEpisodeFiles: b.BatchEpisodeFiles,
	}

	if !b.Preload {
		err := h.App.TorrentstreamRepository().StartStream(c.Request().Context(), opts)
		if err != nil {
			return httpx.Error(c, err)
		}
	} else {
		err := h.App.TorrentstreamRepository().PreloadStream(c.Request().Context(), opts)
		if err != nil {
			return httpx.Error(c, err)
		}
	}

	return httpx.Data(c, true)
}

// HandleTorrentstreamStopStream
//
//	@summary stop a torrent stream.
//	@desc This stops the entire streaming process and drops the torrent if it's below a threshold.
//	@desc This is made to be used while the stream is running.
//	@returns bool
//	@route /api/v1/torrentstream/stop [POST]
func (h *WebHandler) HandleTorrentstreamStopStream(c echo.Context) error {

	err := h.App.TorrentstreamRepository().StopStream()
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, true)
}

// HandleTorrentstreamDropTorrent
//
//	@summary drops a torrent stream.
//	@desc This stops the entire streaming process and drops the torrent completely.
//	@desc This is made to be used to force drop a torrent.
//	@returns bool
//	@route /api/v1/torrentstream/drop [POST]
func (h *WebHandler) HandleTorrentstreamDropTorrent(c echo.Context) error {

	err := h.App.TorrentstreamRepository().DropTorrent()
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, true)
}

// HandleGetTorrentstreamBatchHistory
//
//	@summary returns the most recent batch selected.
//	@desc This returns the most recent batch selected.
//	@returns torrentstream.BatchHistoryResponse
//	@route /api/v1/torrentstream/batch-history [POST]
func (h *WebHandler) HandleGetTorrentstreamBatchHistory(c echo.Context) error {
	type body struct {
		MediaID int `json:"mediaId"`
	}
	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if b.MediaID == 0 {
		return httpx.Data(c, &torrentstream.BatchHistoryResponse{})
	}

	ret := h.App.TorrentstreamRepository().GetBatchHistory(b.MediaID)
	return httpx.Data(c, ret)
}

// HandleDeleteTorrentstreamBatchHistory
//
//	@summary deletes the saved batch selection.
//	@desc This clears the saved previous batch selection for a media entry.
//	@returns bool
//	@route /api/v1/torrentstream/batch-history/delete [POST]
func (h *WebHandler) HandleDeleteTorrentstreamBatchHistory(c echo.Context) error {
	type body struct {
		MediaID int `json:"mediaId"`
	}
	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if err := h.App.TorrentstreamRepository().DeleteBatchHistory(b.MediaID); err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, true)
}

// route /api/v1/torrentstream/stream/*
func (h *WebHandler) HandleTorrentstreamServeStream(c echo.Context) error {
	h.App.TorrentstreamRepository().HTTPStreamHandler().ServeHTTP(c.Response().Writer, c.Request())
	return nil
}
