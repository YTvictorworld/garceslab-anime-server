// Package webapi keeps the routes of the torrent clients, a parked feature (see ../README.md):
// listing the torrents of qBittorrent, Transmission or the built-in client, acting on them, and
// sending torrents to them. The handlers keep their names, @route comments and request bodies, and
// the file keeps the name torrent_client.go, so the generated API types of the web
// (API_ENDPOINTS.TORRENT_CLIENT) don't change. Every route answers 501 feature_parked.
package webapi

import (
	"seanime/internal/modules/catalog/contracts/anilist"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/parked/torrentclients/contracts"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Feature is the name in the answer of every route.
const Feature = "Torrent clients"

// Handler serves the parked routes.
type Handler struct{}

// NewHandler returns the parked routes' handlers.
func NewHandler() *Handler { return &Handler{} }

// The routes return or take these types (see their @returns and bodies).
var (
	_ *anilist.BaseAnime
	_ *hibiketorrent.AnimeTorrent
	_ *contracts.Torrent
	_ *contracts.TorrentDetails
)

// HandleGetActiveTorrentList
//
//	@summary returns all active torrents.
//	@desc This handler is used by the client to display the active torrents.
//
//	@route /api/v1/torrent-client/list [GET]
//	@returns []contracts.Torrent
func (h *Handler) HandleGetActiveTorrentList(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleTorrentClientAction
//
//	@summary performs an action on a torrent.
//	@desc This handler is used to pause, resume or remove a torrent.
//	@route /api/v1/torrent-client/action [POST]
//	@returns bool
func (h *Handler) HandleTorrentClientAction(c echo.Context) error {
	type body struct {
		Hash          string `json:"hash,omitempty"`
		Action        string `json:"action"`
		Dir           string `json:"dir,omitempty"`
		Tracker       string `json:"tracker,omitempty"`
		Name          string `json:"name,omitempty"`
		Value         bool   `json:"value,omitempty"`
		Index         int    `json:"index,omitempty"`
		Priority      int    `json:"priority,omitempty"`
		DownloadLimit int    `json:"downloadLimit,omitempty"`
		UploadLimit   int    `json:"uploadLimit,omitempty"`
		Magnet        string `json:"magnet,omitempty"`
	}
	return parking.Respond(c, Feature)
}

// HandleGetBuiltInTorrentDetails
//
//	@summary returns details for a torrent managed by the Seanime torrent client.
//	@route /api/v1/torrent-client/details [GET]
//	@returns seanime.TorrentDetails
func (h *Handler) HandleGetBuiltInTorrentDetails(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleTorrentClientGetFiles
//
//	@summary gets the files of a torrent.
//	@desc This handler is used to get the files of a torrent.
//	@route /api/v1/torrent-client/get-files [POST]
//	@returns []string
func (h *Handler) HandleTorrentClientGetFiles(c echo.Context) error {
	type body struct {
		Torrent  *hibiketorrent.AnimeTorrent `json:"torrent"`
		Provider string                      `json:"provider"`
	}
	return parking.Respond(c, Feature)
}

// HandleTorrentClientDownload
//
//	@summary adds torrents to the torrent client.
//	@desc It fetches the magnets from the provided URLs and adds them to the torrent client.
//	@desc If smart select is enabled, it will try to select the best torrent based on the missing episodes.
//	@route /api/v1/torrent-client/download [POST]
//	@returns bool
func (h *Handler) HandleTorrentClientDownload(c echo.Context) error {
	type body struct {
		Torrents    []hibiketorrent.AnimeTorrent `json:"torrents"`
		Destination string                       `json:"destination"`
		SmartSelect struct {
			Enabled               bool  `json:"enabled"`
			MissingEpisodeNumbers []int `json:"missingEpisodeNumbers"`
		} `json:"smartSelect"`
		Deselect struct {
			Enabled bool  `json:"enabled"`
			Indices []int `json:"indices"`
		} `json:"deselect,omitempty"`
		Media *anilist.BaseAnime `json:"media"`
	}
	return parking.Respond(c, Feature)
}

// HandleTorrentClientAddMagnetFromRule
//
//	@summary adds magnets to the torrent client based on the AutoDownloader item.
//	@desc This is used to download torrents that were queued by the AutoDownloader.
//	@desc The item will be removed from the queue if the magnet was added successfully.
//	@desc The AutoDownloader items should be re-fetched after this.
//	@route /api/v1/torrent-client/rule-magnet [POST]
//	@returns bool
func (h *Handler) HandleTorrentClientAddMagnetFromRule(c echo.Context) error {
	type body struct {
		MagnetUrl    string `json:"magnetUrl"`
		RuleId       uint   `json:"ruleId"`
		QueuedItemId uint   `json:"queuedItemId"`
	}
	return parking.Respond(c, Feature)
}
