// Package mediaplayers is the skeleton of the desktop media players, a parked feature: playing
// episodes in mpv, VLC, MPC-HC or IINA on the server's computer, tracking their progress there
// (the desktop playback manager), and the old global manual progress tracking for external player
// links. It is switched off: its routes answer 501 feature_parked, and Player and ManualTracking
// return ErrParked. README.md has what it did, the TODO list to bring it back and where the old
// code is (git tag before-parking).
//
// Direct streams (the web and TV players), debrid and torrent streaming, continue-watching and the
// TV's per-device tracking of direct play (internal/profiles/sessions) are not part of it.
//
// Only internal/host imports this package: it lists the module so the routes stay.
package mediaplayers

import (
	"context"
	"seanime/internal/parked/mediaplayers/contracts"
	"seanime/internal/parked/mediaplayers/webapi"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Module is the parked desktop media players (a host.Module).
type Module struct {
	api *webapi.Handler
}

// New builds the skeleton. It needs nothing: it does nothing.
func New() *Module { return &Module{api: webapi.NewHandler()} }

// Name is the module's name in logs.
func (m *Module) Name() string { return "mediaplayers" }

// Routes adds the old routes to the /api/v1 group; all of them answer 501 feature_parked.
func (m *Module) Routes(v1 *echo.Group) {
	v1.POST("/media-player/start", m.api.HandleStartDefaultMediaPlayer)
	v1.POST("/playback-manager/play", m.api.HandlePlaybackPlayVideo)
	v1.POST("/playback-manager/play-random", m.api.HandlePlaybackPlayRandomVideo)
	v1.POST("/playback-manager/next-episode", m.api.HandlePlaybackPlayNextEpisode)
	v1.GET("/playback-manager/next-episode", m.api.HandlePlaybackGetNextEpisode)
	v1.POST("/playback-manager/autoplay-next-episode", m.api.HandlePlaybackAutoPlayNextEpisode)
	v1.POST("/playback-manager/start-playlist", m.api.HandlePlaybackStartPlaylist)
	v1.POST("/playback-manager/playlist-next", m.api.HandlePlaybackPlaylistNext)
	v1.POST("/playback-manager/cancel-playlist", m.api.HandlePlaybackCancelCurrentPlaylist)
}

// Parked marks the module as a parked feature: internal/host logs "Module parked" for it.
func (m *Module) Parked() bool { return true }

// Start does nothing.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// Player is the switched-off desktop media player: every call returns ErrParked.
func (m *Module) Player() contracts.Player { return offPlayer{} }

// ManualTracking is the switched-off global manual tracking: every call returns ErrParked.
func (m *Module) ManualTracking() contracts.ManualTracking { return offTracking{} }

var errParked = parking.Error(webapi.Feature)

// offPlayer is the switched-off Player.
type offPlayer struct{}

func (offPlayer) Start(context.Context) error                  { return errParked }
func (offPlayer) Play(context.Context, string) error           { return errParked }
func (offPlayer) Append(context.Context, string) error         { return errParked }
func (offPlayer) Stream(context.Context, string, string) error { return errParked }
func (offPlayer) Pause(context.Context) error                  { return errParked }
func (offPlayer) Resume(context.Context) error                 { return errParked }
func (offPlayer) SeekTo(context.Context, float64) error        { return errParked }
func (offPlayer) Stop(context.Context) error                   { return errParked }
func (offPlayer) Status(context.Context) (*contracts.PlaybackStatus, bool, error) {
	return nil, false, errParked
}

// offTracking is the switched-off ManualTracking.
type offTracking struct{}

func (offTracking) Start(context.Context, string, int, int) error { return errParked }
func (offTracking) SyncProgress(context.Context) (int, error)     { return 0, errParked }
func (offTracking) Cancel(context.Context) error                  { return errParked }
