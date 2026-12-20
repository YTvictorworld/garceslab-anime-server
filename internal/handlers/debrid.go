package handlers

import (
	"errors"
	"net/http"
	"path/filepath"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/shared/logging"

	"github.com/labstack/echo/v4"
)

// errMissingMedia answers a request that should name its anime but has no "media" (a hand-made
// request; the TV and the web always send it). It used to be a nil dereference and a 500 (#209).
var errMissingMedia = errors.New("media is required: the request doesn't say which anime it is for")

// Every error these routes answer or log goes through logging.RedactError: a debrid provider's
// error can hold the service's URL with the user's API token (#272).

// HandleGetDebridSettings
//
//	@summary get debrid settings.
//	@desc This returns the debrid settings, without the API key (apiKeyConfigured tells whether one is stored).
//	@returns models.DebridSettings
//	@route /api/v1/debrid/settings [GET]
func (h *Handler) HandleGetDebridSettings(c echo.Context) error {
	debridSettings, found := h.App.Database.GetDebridSettings()
	if !found {
		return h.RespondWithError(c, errors.New("debrid settings not found"))
	}

	return h.RespondWithData(c, debridSettings.ForClient())
}

// HandleSaveDebridSettings
//
//	@summary save debrid settings.
//	@desc This saves the debrid settings.
//	@desc The client should refetch the server status.
//	@desc An empty apiKey keeps the stored key, a new one replaces it and clearApiKey removes it.
//	@desc The answer never holds the key (#277).
//	@returns models.DebridSettings
//	@route /api/v1/debrid/settings [PATCH]
func (h *Handler) HandleSaveDebridSettings(c echo.Context) error {

	type body struct {
		Settings models.DebridSettings `json:"settings"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	// An empty key keeps the stored one (#277); read, merge and write happen under one lock.
	settings, err := h.App.Database.SaveDebridSettingsKeepingKey(&b.Settings)
	if err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	h.App.InitOrRefreshDebridSettings()

	return h.RespondWithData(c, settings.ForClient())
}

// HandleGetDummyDebridSettings
//
//	@summary get dummy debrid settings.
//	@desc This returns the dummy debrid settings.
//	@returns models.DummyDebridSettings
//	@route /api/v1/debrid/dummy/settings [GET]
func (h *Handler) HandleGetDummyDebridSettings(c echo.Context) error {
	if !h.App.FeatureFlags.DummyDebrid {
		return h.RespondWithStatusError(c, http.StatusNotFound, errors.New("dummy debrid is disabled"))
	}

	settings, found := h.App.Database.GetDummyDebridSettings()
	if !found {
		h.App.InitOrRefreshDummyDebridSettings()
		settings, found = h.App.Database.GetDummyDebridSettings()
		if !found {
			return h.RespondWithError(c, errors.New("dummy debrid settings not found"))
		}
	}

	return h.RespondWithData(c, settings)
}

// HandleSaveDummyDebridSettings
//
//	@summary save dummy debrid settings.
//	@desc This saves the dummy debrid settings.
//	@returns models.DummyDebridSettings
//	@route /api/v1/debrid/dummy/settings [PATCH]
func (h *Handler) HandleSaveDummyDebridSettings(c echo.Context) error {
	if !h.App.FeatureFlags.DummyDebrid {
		return h.RespondWithStatusError(c, http.StatusNotFound, errors.New("dummy debrid is disabled"))
	}

	type body struct {
		Settings models.DummyDebridSettings `json:"settings"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	settings, err := h.App.Database.UpsertDummyDebridSettings(&b.Settings)
	if err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	h.App.SecondarySettings.DummyDebrid = settings
	if debridSettings, found := h.App.Database.GetDebridSettings(); found && debridSettings.Enabled && debridSettings.Provider == "dummy" {
		h.App.InitOrRefreshDebridSettings()
	}

	return h.RespondWithData(c, settings)
}

// HandleDebridAddTorrents
//
//	@summary add torrent to debrid.
//	@desc This adds a torrent to the debrid service.
//	@returns bool
//	@route /api/v1/debrid/torrents [POST]
func (h *Handler) HandleDebridAddTorrents(c echo.Context) error {

	type body struct {
		Torrents    []hibiketorrent.AnimeTorrent `json:"torrents"`
		Media       *anilist.BaseAnime           `json:"media"`
		Destination string                       `json:"destination"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	if err := h.guardStrictFilesystemPath(c, b.Destination); err != nil {
		return err
	}

	if b.Media == nil { // #209: was a nil dereference and a 500
		return h.RespondWithStatusError(c, http.StatusBadRequest, errMissingMedia)
	}

	if !h.App.DebridClientRepository.HasProvider() {
		return h.RespondWithError(c, errors.New("debrid provider not set"))
	}

	for _, torrent := range b.Torrents {
		magnet, err := h.App.TorrentRepository.ResolveMagnetLink(&torrent)
		if err != nil {
			if len(b.Torrents) == 1 {
				return h.RespondWithError(c, logging.RedactError(err))
			} else {
				h.App.Logger.Err(logging.RedactError(err)).Msg("debrid: Failed to get magnet link")
				h.App.WSEventManager.SendEvent(events.ErrorToast, err.Error())
				continue
			}
		}

		torrent.MagnetLink = magnet

		// Add the torrent to the debrid service
		_, err = h.App.DebridClientRepository.AddAndQueueTorrent(debrid.AddTorrentOptions{
			MagnetLink:   magnet,
			InfoHash:     torrent.InfoHash,
			SelectFileId: "all",
		}, b.Destination, b.Media.ID)
		if err != nil {
			// If there is only one torrent, return the error
			if len(b.Torrents) == 1 {
				return h.RespondWithError(c, logging.RedactError(err))
			} else {
				// If there are multiple torrents, send an error toast and continue to the next torrent
				h.App.Logger.Err(logging.RedactError(err)).Msg("debrid: Failed to add torrent to debrid")
				h.App.WSEventManager.SendEvent(events.ErrorToast, err.Error())
				continue
			}
		}
	}

	return h.RespondWithData(c, true)
}

// HandleDebridDownloadTorrent
//
//	@summary download torrent from debrid.
//	@desc Manually downloads a torrent from the debrid service locally.
//	@returns bool
//	@route /api/v1/debrid/torrents/download [POST]
func (h *Handler) HandleDebridDownloadTorrent(c echo.Context) error {

	type body struct {
		TorrentItem debrid.TorrentItem `json:"torrentItem"`
		Destination string             `json:"destination"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	if err := h.guardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	if err := h.guardStrictFilesystemPath(c, b.Destination); err != nil {
		return err
	}

	if !filepath.IsAbs(b.Destination) {
		return h.RespondWithError(c, errors.New("destination must be an absolute path"))
	}

	if err := h.guardStrictFilesystemPath(c, b.Destination); err != nil {
		return err
	}

	// Download the torrent locally
	err := h.App.DebridClientRepository.DownloadTorrent(b.TorrentItem, b.Destination)
	if err != nil {
		if errors.Is(err, playback.ErrDownloadAlreadyActive) {
			return h.RespondWithData(c, true)
		}
		return h.RespondWithError(c, logging.RedactError(err))
	}

	// Remove the torrent from the database after the local download starts
	// This prevents the auto downloader from starting a duplicate download
	_ = h.App.Database.DeleteDebridTorrentItemByTorrentItemId(b.TorrentItem.ID)

	return h.RespondWithData(c, true)
}

// HandleDebridCancelDownload
//
//	@summary cancel download from debrid.
//	@desc This cancels a download from the debrid service.
//	@returns bool
//	@route /api/v1/debrid/torrents/cancel [POST]
func (h *Handler) HandleDebridCancelDownload(c echo.Context) error {

	type body struct {
		ItemID string `json:"itemID"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	err := h.App.DebridClientRepository.CancelDownload(b.ItemID)
	if err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	return h.RespondWithData(c, true)
}

// HandleDebridDeleteTorrent
//
//	@summary remove torrent from debrid.
//	@desc This removes a torrent from the debrid service.
//	@returns bool
//	@route /api/v1/debrid/torrent [DELETE]
func (h *Handler) HandleDebridDeleteTorrent(c echo.Context) error {

	type body struct {
		TorrentItem debrid.TorrentItem `json:"torrentItem"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	provider, err := h.App.DebridClientRepository.GetProvider()
	if err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	err = provider.DeleteTorrent(b.TorrentItem.ID)
	if err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	return h.RespondWithData(c, true)
}

// HandleDebridGetTorrents
//
//	@summary get torrents from debrid.
//	@desc This gets the torrents from the debrid service.
//	@returns []debrid.TorrentItem
//	@route /api/v1/debrid/torrents [GET]
func (h *Handler) HandleDebridGetTorrents(c echo.Context) error {

	provider, err := h.App.DebridClientRepository.GetProvider()
	if err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	torrents, err := provider.GetTorrents()
	if err != nil {
		h.App.Logger.Err(logging.RedactError(err)).Msg("debrid: Failed to get torrents")
		return h.RespondWithError(c, logging.RedactError(err))
	}

	queuedItems, err := h.App.Database.GetDebridTorrentItems()
	if err != nil {
		h.App.Logger.Err(logging.RedactError(err)).Msg("debrid: Failed to get queued torrent items")
		return h.RespondWithError(c, logging.RedactError(err))
	}

	providerId := provider.GetSettings().ID
	queuedIds := make(map[string]struct{}, len(queuedItems))
	for _, item := range queuedItems {
		if item == nil || (item.Provider != "" && item.Provider != providerId) {
			continue
		}

		queuedIds[item.TorrentItemID] = struct{}{}
	}

	for _, torrent := range torrents {
		if torrent == nil {
			continue
		}

		_, torrent.IsQueuedForLocalDownload = queuedIds[torrent.ID]
		torrent.IsDownloadingLocally = h.App.DebridClientRepository.IsDownloadActive(torrent.ID)
	}

	return h.RespondWithData(c, torrents)
}

// HandleDebridGetTorrentInfo
//
//	@summary get torrent info from debrid.
//	@desc This gets the torrent info from the debrid service.
//	@returns debrid.TorrentInfo
//	@route /api/v1/debrid/torrents/info [POST]
func (h *Handler) HandleDebridGetTorrentInfo(c echo.Context) error {
	type body struct {
		Torrent hibiketorrent.AnimeTorrent `json:"torrent"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	magnet, err := h.App.TorrentRepository.ResolveMagnetLink(&b.Torrent)
	if err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	b.Torrent.MagnetLink = magnet

	torrentInfo, err := h.App.DebridClientRepository.GetTorrentInfo(debrid.GetTorrentInfoOptions{
		MagnetLink: b.Torrent.MagnetLink,
		InfoHash:   b.Torrent.InfoHash,
	})
	if err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	return h.RespondWithData(c, torrentInfo)
}

// HandleDebridGetTorrentFilePreviews
//
//	@summary get list of torrent files
//	@returns []playback.FilePreview
//	@route /api/v1/debrid/torrents/file-previews [POST]
func (h *Handler) HandleDebridGetTorrentFilePreviews(c echo.Context) error {
	type body struct {
		Torrent       *hibiketorrent.AnimeTorrent `json:"torrent"`
		EpisodeNumber int                         `json:"episodeNumber"`
		Media         *anilist.BaseAnime          `json:"media"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	if b.Media == nil { // #209: was a nil dereference and a 500
		return h.RespondWithStatusError(c, http.StatusBadRequest, errMissingMedia)
	}

	magnet, err := h.App.TorrentRepository.ResolveMagnetLink(b.Torrent)
	if err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	b.Torrent.MagnetLink = magnet

	// Get the media
	animeMetadata, _ := h.App.MetadataProviderRef.Get().GetAnimeMetadata(metadata.AnilistPlatform, b.Media.ID)
	absoluteOffset := 0
	if animeMetadata != nil {
		absoluteOffset = animeMetadata.GetOffset()
	}

	torrentInfo, err := h.App.DebridClientRepository.GetTorrentFilePreviewsFromManualSelection(&playback.GetTorrentFilePreviewsOptions{
		Torrent:        b.Torrent,
		Magnet:         magnet,
		EpisodeNumber:  b.EpisodeNumber,
		Media:          b.Media,
		AbsoluteOffset: absoluteOffset,
	})
	if err != nil {
		return h.RespondWithError(c, logging.RedactError(err))
	}

	return h.RespondWithData(c, torrentInfo)
}

// The debrid stream routes (start, cancel) are the playback module's since refactor step S-15 (d)
// (internal/modules/playback/webapi/debrid.go, the same file name, so the web's endpoint group
// DEBRID keeps them).
