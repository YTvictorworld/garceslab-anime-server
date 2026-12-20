package webapi

import (
	"seanime/internal/releases/localfile"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// The next-episode route returns this type (see its @returns), kept so codegen and the generated
// types don't change.
var _ *localfile.LocalFile

// The manual tracking routes (/playback-manager/manual-tracking/*) and
// /playback-manager/sync-current-progress are not here: they are the playback module's for the
// TV's direct play (per-device tracking in internal/profiles/sessions); only their old global
// tracking answers 501.

// HandlePlaybackPlayVideo
//
//	@summary plays the video with the given path using the default media player.
//	@desc This tells the Playback Manager to play the video using the default media player and start tracking progress.
//	@desc This returns 'true' if the video was successfully played.
//	@route /api/v1/playback-manager/play [POST]
//	@returns bool
func (h *Handler) HandlePlaybackPlayVideo(c echo.Context) error {
	type body struct {
		Path string `json:"path"`
	}
	return parking.Respond(c, Feature)
}

// HandlePlaybackPlayRandomVideo
//
//	@summary plays a random, unwatched video using the default media player.
//	@desc This tells the Playback Manager to play a random, unwatched video using the media player and start tracking progress.
//	@desc It respects the user's progress data and will prioritize "current" and "repeating" media if they are many of them.
//	@desc This returns 'true' if the video was successfully played.
//	@route /api/v1/playback-manager/play-random [POST]
//	@returns bool
func (h *Handler) HandlePlaybackPlayRandomVideo(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandlePlaybackPlayNextEpisode
//
//	@summary plays the next episode of the currently playing media.
//	@desc This will play the next episode of the currently playing media.
//	@desc This is non-blocking so the client should prevent multiple calls until the next status is received.
//	@route /api/v1/playback-manager/next-episode [POST]
//	@returns bool
func (h *Handler) HandlePlaybackPlayNextEpisode(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandlePlaybackGetNextEpisode
//
//	@summary gets the next episode of the currently playing media.
//	@desc This is used by the client's autoplay feature
//	@route /api/v1/playback-manager/next-episode [GET]
//	@returns *localfile.LocalFile
func (h *Handler) HandlePlaybackGetNextEpisode(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandlePlaybackAutoPlayNextEpisode
//
//	@summary plays the next episode of the currently playing media.
//	@desc This will play the next episode of the currently playing media.
//	@route /api/v1/playback-manager/autoplay-next-episode [POST]
//	@returns bool
func (h *Handler) HandlePlaybackAutoPlayNextEpisode(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandlePlaybackStartPlaylist
//
//	@summary starts playing a playlist.
//	@desc The client should refetch playlists.
//	@route /api/v1/playback-manager/start-playlist [POST]
//	@returns bool
func (h *Handler) HandlePlaybackStartPlaylist(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandlePlaybackCancelCurrentPlaylist
//
//	@summary ends the current playlist.
//	@desc This will stop the current playlist. This is non-blocking.
//	@route /api/v1/playback-manager/cancel-playlist [POST]
//	@returns bool
func (h *Handler) HandlePlaybackCancelCurrentPlaylist(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandlePlaybackPlaylistNext
//
//	@summary moves to the next item in the current playlist.
//	@desc This is non-blocking so the client should prevent multiple calls until the next status is received.
//	@route /api/v1/playback-manager/playlist-next [POST]
//	@returns bool
func (h *Handler) HandlePlaybackPlaylistNext(c echo.Context) error {
	return parking.Respond(c, Feature)
}
