package webapi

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
	profiles "seanime/internal/modules/profiles/contracts"
	profilesettings "seanime/internal/modules/profiles/contracts/settings"
	"seanime/internal/shared/httpx"
	"seanime/internal/shared/logging"
	"strings"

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
	debridSettings, found := h.App.Database().GetDebridSettings()
	if !found {
		return httpx.Error(c, errors.New("debrid settings not found"))
	}

	// #101: the streaming preferences are the profile's.
	return httpx.Data(c, h.App.EffectiveDebrid(c.Request().Context(), debridSettings.ForClient()))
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
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	// #101: the streaming preferences go to the request's profile; the global values stay.
	ctx := c.Request().Context()
	prev, _ := h.App.Database().GetDebridSettings()
	if err := h.App.SaveProfileDebridFromBody(ctx, prev, &b.Settings); err != nil {
		switch {
		case errors.Is(err, profiles.ErrProfileRequired):
			return httpx.StatusError(c, http.StatusForbidden, err)
		case errors.Is(err, profilesettings.ErrInvalidSetting):
			return httpx.StatusError(c, http.StatusBadRequest, err)
		}
		return httpx.Error(c, err)
	}

	// An empty key keeps the stored one (#277); read, merge and write happen under one lock.
	settings, err := h.App.Database().SaveDebridSettingsKeepingKey(&b.Settings)
	if err != nil {
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	h.App.InitOrRefreshDebridSettings()

	return httpx.Data(c, h.App.EffectiveDebrid(ctx, settings.ForClient()))
}

// HandleGetDummyDebridSettings
//
//	@summary get dummy debrid settings.
//	@desc This returns the dummy debrid settings.
//	@returns models.DummyDebridSettings
//	@route /api/v1/debrid/dummy/settings [GET]
func (h *Handler) HandleGetDummyDebridSettings(c echo.Context) error {
	if !h.App.FeatureFlags().DummyDebrid {
		return httpx.StatusError(c, http.StatusNotFound, errors.New("dummy debrid is disabled"))
	}

	settings, found := h.App.Database().GetDummyDebridSettings()
	if !found {
		h.App.InitOrRefreshDummyDebridSettings()
		settings, found = h.App.Database().GetDummyDebridSettings()
		if !found {
			return httpx.Error(c, errors.New("dummy debrid settings not found"))
		}
	}

	return httpx.Data(c, settings)
}

// HandleSaveDummyDebridSettings
//
//	@summary save dummy debrid settings.
//	@desc This saves the dummy debrid settings.
//	@returns models.DummyDebridSettings
//	@route /api/v1/debrid/dummy/settings [PATCH]
func (h *Handler) HandleSaveDummyDebridSettings(c echo.Context) error {
	if !h.App.FeatureFlags().DummyDebrid {
		return httpx.StatusError(c, http.StatusNotFound, errors.New("dummy debrid is disabled"))
	}

	type body struct {
		Settings models.DummyDebridSettings `json:"settings"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	settings, err := h.App.Database().UpsertDummyDebridSettings(&b.Settings)
	if err != nil {
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	h.App.SetDummyDebridSettings(settings)
	if debridSettings, found := h.App.Database().GetDebridSettings(); found && debridSettings.Enabled && debridSettings.Provider == "dummy" {
		h.App.InitOrRefreshDebridSettings()
	}

	return httpx.Data(c, settings)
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
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	if err := h.Security.GuardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	if err := h.Security.GuardStrictFilesystemPath(c, b.Destination); err != nil {
		return err
	}

	if b.Media == nil { // #209: was a nil dereference and a 500
		return httpx.StatusError(c, http.StatusBadRequest, errMissingMedia)
	}

	if !h.App.DebridClientRepository().HasProvider() {
		return httpx.Error(c, errors.New("debrid provider not set"))
	}

	for _, torrent := range b.Torrents {
		magnet, err := h.App.TorrentRepository().ResolveMagnetLink(&torrent)
		if err != nil {
			if len(b.Torrents) == 1 {
				return httpx.Error(c, logging.RedactServiceError(err))
			} else {
				h.App.Logger().Err(logging.RedactServiceError(err)).Msg("debrid: Failed to get magnet link")
				h.toastRequester(c, err)
				continue
			}
		}

		torrent.MagnetLink = magnet

		// Add the torrent to the debrid service
		_, err = h.App.DebridClientRepository().AddAndQueueTorrent(debrid.AddTorrentOptions{
			MagnetLink:   magnet,
			InfoHash:     torrent.InfoHash,
			SelectFileId: "all",
		}, b.Destination, b.Media.ID)
		if err != nil {
			// If there is only one torrent, return the error
			if len(b.Torrents) == 1 {
				return httpx.Error(c, logging.RedactServiceError(err))
			} else {
				// If there are multiple torrents, send an error toast and continue to the next torrent
				h.App.Logger().Err(logging.RedactServiceError(err)).Msg("debrid: Failed to add torrent to debrid")
				h.toastRequester(c, err)
				continue
			}
		}
	}

	return httpx.Data(c, true)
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
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	if err := h.Security.GuardStrictLocalOnlyAction(c); err != nil {
		return err
	}

	if err := h.Security.GuardStrictFilesystemPath(c, b.Destination); err != nil {
		return err
	}

	if !filepath.IsAbs(b.Destination) {
		return httpx.Error(c, errors.New("destination must be an absolute path"))
	}

	if err := h.Security.GuardStrictFilesystemPath(c, b.Destination); err != nil {
		return err
	}

	// Download the torrent locally
	err := h.App.DebridClientRepository().DownloadTorrent(b.TorrentItem, b.Destination)
	if err != nil {
		if errors.Is(err, playback.ErrDownloadAlreadyActive) {
			return httpx.Data(c, true)
		}
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	// Remove the torrent from the database after the local download starts
	// This prevents the auto downloader from starting a duplicate download
	_ = h.App.Database().DeleteDebridTorrentItemByTorrentItemId(b.TorrentItem.ID)

	return httpx.Data(c, true)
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
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	err := h.App.DebridClientRepository().CancelDownload(b.ItemID)
	if err != nil {
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	return httpx.Data(c, true)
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
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	provider, err := h.App.DebridClientRepository().GetProvider()
	if err != nil {
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	err = provider.DeleteTorrent(b.TorrentItem.ID)
	if err != nil {
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	return httpx.Data(c, true)
}

// HandleDebridGetTorrents
//
//	@summary get torrents from debrid.
//	@desc This gets the torrents from the debrid service.
//	@returns []debrid.TorrentItem
//	@route /api/v1/debrid/torrents [GET]
func (h *Handler) HandleDebridGetTorrents(c echo.Context) error {

	provider, err := h.App.DebridClientRepository().GetProvider()
	if err != nil {
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	torrents, err := provider.GetTorrents()
	if err != nil {
		h.App.Logger().Err(logging.RedactServiceError(err)).Msg("debrid: Failed to get torrents")
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	queuedItems, err := h.App.Database().GetDebridTorrentItems()
	if err != nil {
		h.App.Logger().Err(logging.RedactServiceError(err)).Msg("debrid: Failed to get queued torrent items")
		return httpx.Error(c, logging.RedactServiceError(err))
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
		torrent.IsDownloadingLocally = h.App.DebridClientRepository().IsDownloadActive(torrent.ID)
	}

	return httpx.Data(c, torrents)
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
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	magnet, err := h.App.TorrentRepository().ResolveMagnetLink(&b.Torrent)
	if err != nil {
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	b.Torrent.MagnetLink = magnet

	torrentInfo, err := h.App.DebridClientRepository().GetTorrentInfo(debrid.GetTorrentInfoOptions{
		MagnetLink: b.Torrent.MagnetLink,
		InfoHash:   b.Torrent.InfoHash,
	})
	if err != nil {
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	return httpx.Data(c, torrentInfo)
}

// HandleDebridGetTorrentFilePreviews
//
//	@summary get list of torrent files
//	@desc An empty list means the release holds no video file. A failure answers 500 with "errorCode": FILE_LIST_PENDING (the file list couldn't be read in time; "details.canStartWithoutFile" tells whether auto-select or a start without a file can still play it), DEBRID_ERROR or INVALID_TORRENT, and "retryable".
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
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	if b.Media == nil { // #209: was a nil dereference and a 500
		return httpx.StatusError(c, http.StatusBadRequest, errMissingMedia)
	}

	magnet, err := h.App.TorrentRepository().ResolveMagnetLink(b.Torrent)
	if err != nil {
		// #151: an invalid release (INVALID_TORRENT); #278: no tracker passkey
		return httpx.Error(c, playback.InvalidTorrentError(logging.ClientError(err).Error(), err)) // #363: no extension dump
	}

	b.Torrent.MagnetLink = magnet

	// Get the media
	animeMetadata, _ := h.App.MetadataProviderRef().Get().GetAnimeMetadata(metadata.AnilistPlatform, b.Media.ID)
	absoluteOffset := 0
	if animeMetadata != nil {
		absoluteOffset = animeMetadata.GetOffset()
	}

	torrentInfo, err := h.App.DebridClientRepository().GetTorrentFilePreviewsFromManualSelection(&playback.GetTorrentFilePreviewsOptions{
		Torrent:        b.Torrent,
		Magnet:         magnet,
		EpisodeNumber:  b.EpisodeNumber,
		Media:          b.Media,
		AbsoluteOffset: absoluteOffset,
	})
	if err != nil {
		// #151: with its reason ("errorCode", playback.FilePreviewsError), redacted
		return httpx.Error(c, logging.RedactServiceError(err))
	}

	return httpx.Data(c, torrentInfo)
}

// The debrid stream routes (start, cancel) are the playback module's since refactor step S-15 (d)
// (internal/modules/playback/webapi/debrid.go, the same file name, so the web's endpoint group
// DEBRID keeps them).

// toastRequester shows a failed torrent of a batch to the device that asked, redacted (no link,
// host or address of the debrid service): it was broadcast to every client with its raw text
// (review of #376).
func (h *Handler) toastRequester(c echo.Context, err error) {
	clientID := requesterID(c)
	if clientID == "" {
		return // logged already; nobody to tell
	}
	h.App.WSEventManager().SendEventTo(clientID, events.ErrorToast, logging.RedactServiceError(err).Error())
}

// requesterID is the requesting device's client id (the client identity middleware's).
func requesterID(c echo.Context) string {
	if v, ok := c.Get("Seanime-Client-Id").(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}
