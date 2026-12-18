// Package nakama is the skeleton of Nakama, a parked feature: connecting this server to another
// Seanime server (the host) to browse and stream its library, sharing this server's library as a
// host, and watch parties (synchronised playback with chat, directly or through the Seanime
// Rooms relay). It is switched off: its routes answer 501 feature_parked, and Nakama returns
// ErrParked. README.md has what it did, the TODO list to bring it back and where the old code is
// (git tag before-parking).
//
// The Nakama settings (models.NakamaSettings) still load and save, and the library and TV types
// that mention Nakama (Anime_NakamaEntryLibraryData, _isNakamaEpisode) keep their fields; they
// are just never filled.
//
// Only internal/host imports this package: it lists the module so the routes stay.
package nakama

import (
	"context"
	"seanime/internal/parked/nakama/contracts"
	"seanime/internal/parked/nakama/webapi"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Module is the parked Nakama (a host.Module).
type Module struct {
	api *webapi.Handler
}

// New builds the skeleton. It needs nothing: it does nothing.
func New() *Module { return &Module{api: webapi.NewHandler()} }

// Name is the module's name in logs.
func (m *Module) Name() string { return "nakama" }

// Routes adds the old routes to the /api/v1 group; all of them answer 501 feature_parked.
func (m *Module) Routes(v1 *echo.Group) {
	g := v1.Group("/nakama")
	g.GET("/ws", m.api.HandleNakamaWebSocket)
	g.POST("/message", m.api.HandleSendNakamaMessage)
	g.POST("/reconnect", m.api.HandleNakamaReconnectToHost)
	g.POST("/cleanup", m.api.HandleNakamaRemoveStaleConnections)
	g.GET("/room/available", m.api.HandleNakamaRoomsAvailable)
	g.POST("/room/create", m.api.HandleNakamaCreateAndJoinRoom)
	g.POST("/room/disconnect", m.api.HandleNakamaDisconnectFromRoom)
	g.GET("/host/anime/library", m.api.HandleGetNakamaAnimeLibrary)
	g.GET("/host/anime/library/shared", m.api.HandleGetNakamaAnimeLibraryShared)
	g.GET("/host/anime/library/files/:id", m.api.HandleGetNakamaAnimeLibraryFiles)
	g.GET("/host/anime/library/files", m.api.HandleGetNakamaAnimeAllLibraryFiles)
	g.POST("/play", m.api.HandleNakamaPlayVideo)
	g.GET("/host/torrentstream/stream", m.api.HandleNakamaHostTorrentstreamServeStream)
	g.HEAD("/host/torrentstream/stream", m.api.HandleNakamaHostTorrentstreamServeStream)
	g.GET("/host/anime/library/stream", m.api.HandleNakamaHostAnimeLibraryServeStream)
	g.HEAD("/host/anime/library/stream", m.api.HandleNakamaHostAnimeLibraryServeStream)
	g.GET("/host/debridstream/stream", m.api.HandleNakamaHostDebridstreamServeStream)
	g.HEAD("/host/debridstream/stream", m.api.HandleNakamaHostDebridstreamServeStream)
	g.GET("/host/debridstream/url", m.api.HandleNakamaHostGetDebridstreamURL)
	g.GET("/stream", m.api.HandleNakamaProxyStream)
	g.HEAD("/stream", m.api.HandleNakamaProxyStream)
	g.POST("/watch-party/create", m.api.HandleNakamaCreateWatchParty)
	g.POST("/watch-party/join", m.api.HandleNakamaJoinWatchParty)
	g.POST("/watch-party/leave", m.api.HandleNakamaLeaveWatchParty)
	g.POST("/watch-party/chat", m.api.HandleNakamaSendChatMessage)
}

// Parked marks the module as a parked feature: internal/host logs "Module parked" for it.
func (m *Module) Parked() bool { return true }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// Nakama is the switched-off feature: every call returns ErrParked.
func (m *Module) Nakama() contracts.Nakama { return off{} }

var errParked = parking.Error(webapi.Feature)

// off is the switched-off Nakama.
type off struct{}

func (off) ConnectToHost(context.Context) error { return errParked }
func (off) HostAnimeLibrary(context.Context) (*contracts.NakamaAnimeLibrary, error) {
	return nil, errParked
}
func (off) CreateWatchParty(context.Context, *contracts.WatchPartySessionSettings) error {
	return errParked
}
func (off) Status(context.Context) (*contracts.NakamaStatus, error) { return nil, errParked }
