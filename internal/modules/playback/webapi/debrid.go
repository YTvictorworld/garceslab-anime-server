package webapi

import (
	"errors"
	"net/http"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/playback/application/viewersessions"
	playback "seanime/internal/modules/playback/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"
	"seanime/internal/shared/httpx"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// The debrid stream routes: start and cancel a debrid stream with its viewing slot (Garceslab
// Anime phase 2: a direct stream takes a viewer session, a relayed one the playback lane).
// Refactor step S-15 (d) moved them here from internal/handlers/debrid.go; the file keeps that
// name, so the web's endpoint group (DEBRID) doesn't change. The other debrid routes (the
// settings, the torrents on the account) are the debrid module's (webapi/debrid.go, since
// refactor step S-19 (b)).

// desktopMediaPlayersFeature is the name in the answer of a stream start that asks for the parked
// desktop media player (playbackType "default").
const desktopMediaPlayersFeature = "Desktop media players"

// debridRoutes adds the debrid stream routes.
func (h *Handler) debridRoutes(v1 *echo.Group) {
	v1.POST("/debrid/stream/start", h.HandleDebridStartStream)
	v1.POST("/debrid/stream/cancel", h.HandleDebridCancelStream)
}

// respondPlaybackSlotError answers 409 for LANES_FULL and PLAYBACK_BUSY.
func respondPlaybackSlotError(c echo.Context, err error) error {
	if errors.Is(err, sessions.ErrLanesFull) || errors.Is(err, profiles.ErrPlaybackBusy) {
		return httpx.StatusError(c, http.StatusConflict, err)
	}
	if errors.Is(err, sessions.ErrNoClientID) {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	return httpx.Error(c, err)
}

// HandleDebridStartStream
//
//	@summary start stream from debrid.
//	@desc This starts streaming a torrent from the debrid service.
//	@returns bool
//	@route /api/v1/debrid/stream/start [POST]
func (h *Handler) HandleDebridStartStream(c echo.Context) error {
	type body struct {
		MediaId           int                              `json:"mediaId"`
		EpisodeNumber     int                              `json:"episodeNumber"`
		AniDBEpisode      string                           `json:"aniDBEpisode"`
		AutoSelect        bool                             `json:"autoSelect"`
		Torrent           *hibiketorrent.AnimeTorrent      `json:"torrent"`
		FileId            string                           `json:"fileId"`
		FileIndex         *int                             `json:"fileIndex"`
		PlaybackType      playback.StreamPlaybackType      `json:"playbackType"` // "default", "externalPlayerLink", "nativeplayer" or "browser"
		ClientId          string                           `json:"clientId"`
		BatchEpisodeFiles *hibiketorrent.BatchEpisodeFiles `json:"batchEpisodeFiles"`
		ClientProfile     *playback.ClientProfileBody      `json:"clientProfile,omitempty"`    // #100: a "browser" start's capabilities (old clients send none)
		Quality           string                           `json:"quality,omitempty"`          // #100: the quality it asks for ("": the default for its network)
		AudioTrack        int64                            `json:"audioTrack,omitempty"`       // #100: the audio track it asks for (0: the file's default)
		QualityByNetwork  map[string]string                `json:"qualityByNetwork,omitempty"` // #100: the person's pick per place ("home", "away")
		ReuseRelease      bool                             `json:"reuseRelease,omitempty"`     // #100: start the release this client plays again (no auto-select)
		OriginalStalled   bool                             `json:"originalStalled,omitempty"`  // #100: the original stalled in this browser; Auto converts under its bitrate
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	// The desktop media player is parked: refuse before selecting the torrent, adding it to the
	// debrid service and waiting for its cache, instead of failing at the very end.
	if b.PlaybackType == playback.PlaybackTypeDefault {
		return parking.Respond(c, desktopMediaPlayersFeature)
	}

	b.ClientId = h.requestClientID(c, b.ClientId)

	err := h.sessions.Start(c.Request().Context(), &playback.StartStreamOptions{
		MediaId:           b.MediaId,
		EpisodeNumber:     b.EpisodeNumber,
		AniDBEpisode:      b.AniDBEpisode,
		Torrent:           b.Torrent,
		FileId:            b.FileId,
		FileIndex:         b.FileIndex,
		UserAgent:         c.Request().Header.Get("User-Agent"),
		ClientId:          b.ClientId,
		PlaybackType:      b.PlaybackType,
		AutoSelect:        b.AutoSelect,
		BatchEpisodeFiles: b.BatchEpisodeFiles,
		ClientProfile:     clientProfileToDomain(b.ClientProfile),
		Quality:           b.Quality,
		AudioTrack:        b.AudioTrack,
		QualityByNetwork:  b.QualityByNetwork,
		ReuseRelease:      b.ReuseRelease,
		OriginalStalled:   b.OriginalStalled,
		Network:           h.requestNetwork(c),
	}, h.device(c))
	if slotErr, ok := errors.AsType[*viewersessions.SlotError](err); ok {
		return respondPlaybackSlotError(c, slotErr.Err)
	}
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, true)
}

// HandleDebridCancelStream
//
//	@summary cancel stream from debrid.
//	@desc This cancels a stream from the debrid service.
//	@returns bool
//	@route /api/v1/debrid/stream/cancel [POST]
func (h *Handler) HandleDebridCancelStream(c echo.Context) error {
	type body struct {
		Options *playback.CancelStreamOptions `json:"options"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	// Garceslab Anime phase 2: cancel the requesting client's direct stream (and free its viewing
	// slot); without one, the relayed stream as upstream.
	h.sessions.Cancel(h.requestClientID(c, ""), b.Options)

	return httpx.Data(c, true)
}
