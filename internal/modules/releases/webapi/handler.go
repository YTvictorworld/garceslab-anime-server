// Package webapi has the releases module's routes (refactor step S-19 (b)): the torrent search
// (with the debrid services' instant availability) and the server's auto-select profile (a
// profile's own one through the profiles module's hooks). They moved here from
// internal/handlers/torrent_search.go; their paths, answers and file name (the web's endpoint
// group) are the same.
package webapi

import (
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/modules/catalog/contracts/anime"
	debrid "seanime/internal/modules/debrid/contracts"
	playback "seanime/internal/modules/playback/contracts"
	"seanime/internal/torrents/torrent"
	"seanime/internal/util/result"

	"github.com/labstack/echo/v4"
)

// App is what the routes read from the legacy app (core.App) until its parts move into modules;
// internal/host passes an adapter (internal/host/legacyapp).
type App interface {
	Database() *db.Database
	DebridSettings() *models.DebridSettings
	TorrentRepository() *torrent.Repository
	// DebridClientRepository is the playback module's debrid client (nil: none).
	DebridClientRepository() playback.DebridClient
}

// ProfileHooks are the per-profile parts of the auto-select routes (the profiles module's hooks):
// the request's profile's own auto-select profile. handled is false without the profiles runtime
// or a profile, and the server's profile applies.
type ProfileHooks interface {
	ProfileAutoSelect(c echo.Context) (handled bool, p *anime.AutoSelectProfile, err error)
	SaveProfileAutoSelect(c echo.Context, p *anime.AutoSelectProfile) (handled bool, saved *anime.AutoSelectProfile, err error)
	DeleteProfileAutoSelect(c echo.Context) (handled bool, err error)
}

// Deps are what the routes need.
type Deps struct {
	App      App
	Profiles ProfileHooks
}

// Handler serves the torrent search and auto-select routes.
type Handler struct {
	App      App
	Profiles ProfileHooks

	// debridInstantAvailabilityCache is the debrid services' instant availability of a search's
	// torrents, by their hashes.
	debridInstantAvailabilityCache *result.Cache[string, map[string]debrid.TorrentItemInstantAvailability]
}

// NewHandler builds the handler.
func NewHandler(deps Deps) *Handler {
	return &Handler{
		App:                            deps.App,
		Profiles:                       deps.Profiles,
		debridInstantAvailabilityCache: result.NewCache[string, map[string]debrid.TorrentItemInstantAvailability](),
	}
}

// Routes adds the torrent search and auto-select routes to the /api/v1 group, as
// internal/handlers/routes.go did.
func (h *Handler) Routes(v1 *echo.Group) {
	//
	// Torrent / Torrent Client
	//

	v1.POST("/torrent/search", h.HandleSearchTorrent)
	// The torrent clients are parked: internal/parked/torrentclients mounts the /torrent-client
	// routes (501).

	//
	// Auto Select
	//

	v1.GET("/auto-select/profile", h.HandleGetAutoSelectProfile)
	v1.POST("/auto-select/profile", h.HandleSaveAutoSelectProfile)
	v1.DELETE("/auto-select/profile", h.HandleDeleteAutoSelectProfile)
}
