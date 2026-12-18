// Package webapi keeps the routes of Nakama (watch together), a parked feature (see
// ../README.md). Every route answers 501 with the code feature_parked. The handlers keep their
// names, @route comments and request bodies, and the file keeps the name nakama.go, so the
// generated API types of the web and the TV (API_ENDPOINTS.NAKAMA) don't change.
package webapi

import (
	"seanime/internal/parked/nakama/contracts"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Feature is the name in the answer of every route.
const Feature = "Nakama"

// Handler serves the parked routes.
type Handler struct{}

// NewHandler returns the parked routes' handlers.
func NewHandler() *Handler { return &Handler{} }

// HandleNakamaWebSocket handles WebSocket connections for Nakama peers
//
//	@summary handles WebSocket connections for Nakama peers.
//	@desc This endpoint handles WebSocket connections from Nakama peers when this instance is acting as a host.
//	@route /api/v1/nakama/ws [GET]
func (h *Handler) HandleNakamaWebSocket(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleSendNakamaMessage
//
//	@summary sends a custom message through Nakama.
//	@desc This allows sending custom messages to connected peers or the host.
//	@route /api/v1/nakama/message [POST]
//	@returns contracts.MessageResponse
func (h *Handler) HandleSendNakamaMessage(c echo.Context) error {
	type body struct {
		MessageType string      `json:"messageType"`
		Payload     interface{} `json:"payload"`
		PeerID      string      `json:"peerId,omitempty"` // If specified, send to specific peer (host only)
	}
	return parking.Respond(c, Feature)
}

// HandleGetNakamaAnimeLibrary
//
//	@summary shares the local anime collection with Nakama clients.
//	@desc This creates a new LibraryCollection struct and returns it.
//	@desc This is used to share the local anime collection with Nakama clients.
//	@route /api/v1/nakama/host/anime/library [GET]
//	@returns contracts.NakamaAnimeLibrary
func (h *Handler) HandleGetNakamaAnimeLibrary(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleGetNakamaAnimeLibraryShared
//
//	@summary returns true if the library is being shared.
//	@desc This is used by Nakama peers to check if the library is being shared.
//	@route /api/v1/nakama/host/anime/library/shared [GET]
//	@returns bool
func (h *Handler) HandleGetNakamaAnimeLibraryShared(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleGetNakamaAnimeLibraryFiles
//
//	@summary return the local files for the given AniList anime media id.
//	@desc This is used by the anime media entry pages to get all the data about the anime.
//	@route /api/v1/nakama/host/anime/library/files/{id} [POST]
//	@param id - int - true - "AniList anime media ID"
//	@returns contracts.NakamaLocalFiles
func (h *Handler) HandleGetNakamaAnimeLibraryFiles(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleGetNakamaAnimeAllLibraryFiles
//
//	@summary return all the local files for the host.
//	@desc This is used to share the local anime collection with Nakama clients.
//	@route /api/v1/nakama/host/anime/library/files [POST]
//	@returns contracts.NakamaLocalFiles
func (h *Handler) HandleGetNakamaAnimeAllLibraryFiles(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleNakamaPlayVideo
//
//	@summary plays the media from the host.
//	@route /api/v1/nakama/play [POST]
//	@returns bool
func (h *Handler) HandleNakamaPlayVideo(c echo.Context) error {
	type body struct {
		Path                string `json:"path"`
		MediaId             int    `json:"mediaId"`
		AniDBEpisode        string `json:"anidbEpisode"`
		ClientId            string `json:"clientId"`
		ForcePlaybackMethod string `json:"forcePlaybackMethod,omitempty"`
	}
	return parking.Respond(c, Feature)
}

// Note: This is not used anymore. Each peer will independently stream the torrent.
// route /api/v1/nakama/host/torrentstream/stream
// Allows peers to stream the currently playing torrent.
func (h *Handler) HandleNakamaHostTorrentstreamServeStream(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// route /api/v1/nakama/host/debridstream/stream
// Allows peers to stream the currently playing torrent.
func (h *Handler) HandleNakamaHostDebridstreamServeStream(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// route /api/v1/nakama/host/debridstream/url
// Returns the debrid stream URL for direct access by peers to avoid host bandwidth usage
func (h *Handler) HandleNakamaHostGetDebridstreamURL(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// route /api/v1/nakama/host/anime/library/stream?path={base64_encoded_path}
func (h *Handler) HandleNakamaHostAnimeLibraryServeStream(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// route /api/v1/nakama/stream
// Proxies stream requests to the host. It inserts the Nakama password in the headers.
// It checks if the password is valid.
// For debrid streams, it redirects directly to the debrid service to avoid host bandwidth usage.
func (h *Handler) HandleNakamaProxyStream(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleNakamaReconnectToHost
//
//	@summary reconnects to the Nakama host.
//	@desc This attempts to reconnect to the configured Nakama host if the connection was lost.
//	@route /api/v1/nakama/reconnect [POST]
//	@returns contracts.MessageResponse
func (h *Handler) HandleNakamaReconnectToHost(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleNakamaRemoveStaleConnections
//
//	@summary removes stale peer connections.
//	@desc This removes peer connections that haven't responded to ping messages for a while.
//	@route /api/v1/nakama/cleanup [POST]
//	@returns contracts.MessageResponse
func (h *Handler) HandleNakamaRemoveStaleConnections(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleNakamaRoomsAvailable
//
//	@summary returns true if the Rooms API is available.
//	@route /api/v1/nakama/room/available [GET]
//	@returns bool
func (h *Handler) HandleNakamaRoomsAvailable(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleNakamaCreateAndJoinRoom
//
//	@summary creates a Seanime Room and connects to it as host.
//	@desc This creates a room on the Seanime Rooms relay server and connects as the host. Peers can then join using the returned URL.
//	@route /api/v1/nakama/room/create [POST]
//	@returns bool
func (h *Handler) HandleNakamaCreateAndJoinRoom(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleNakamaDisconnectFromRoom
//
//	@summary disconnects the host from the current room.
//	@desc This closes the room connection and returns to direct mode.
//	@route /api/v1/nakama/room/disconnect [POST]
//	@returns bool
func (h *Handler) HandleNakamaDisconnectFromRoom(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleNakamaCreateWatchParty
//
//	@summary creates a new watch party session.
//	@desc This creates a new watch party that peers can join to watch content together in sync.
//	@route /api/v1/nakama/watch-party/create [POST]
//	@returns bool
func (h *Handler) HandleNakamaCreateWatchParty(c echo.Context) error {
	type body struct {
		Settings *contracts.WatchPartySessionSettings `json:"settings"`
	}
	return parking.Respond(c, Feature)
}

// HandleNakamaJoinWatchParty
//
//	@summary joins an existing watch party.
//	@desc This allows a peer to join an active watch party session.
//	@route /api/v1/nakama/watch-party/join [POST]
//	@returns bool
func (h *Handler) HandleNakamaJoinWatchParty(c echo.Context) error {
	type body struct {
		ClientId string `json:"clientId"`
	}
	return parking.Respond(c, Feature)
}

// HandleNakamaLeaveWatchParty
//
//	@summary leaves the current watch party.
//	@desc This removes the user from the active watch party session.
//	@route /api/v1/nakama/watch-party/leave [POST]
//	@returns bool
func (h *Handler) HandleNakamaLeaveWatchParty(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleNakamaSendChatMessage
//
//	@summary sends a chat message in a watch party.
//	@desc This sends a chat message to all participants in the active watch party session.
//	@route /api/v1/nakama/watch-party/chat [POST]
//	@returns bool
func (h *Handler) HandleNakamaSendChatMessage(c echo.Context) error {
	type body struct {
		Message string `json:"message"`
	}
	return parking.Respond(c, Feature)
}
