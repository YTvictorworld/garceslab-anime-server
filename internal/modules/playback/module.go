// Package playback is the playback module: starting and cancelling the debrid streams (one slot
// for the relayed stream and one per client for direct streams), refactor step S-15 (see
// README.md).
//
// This file wires the module (only internal/host imports it): New builds the debrid stream start
// from what host passes in Deps. Other code uses the module only through contracts/.
package playback

import (
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/directstream"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/platform"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/playback/application/debridstream"
	playback "seanime/internal/modules/playback/contracts"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/torrents/torrent"
	"seanime/internal/util"

	"github.com/rs/zerolog"
)

// Deps is what the module needs. core.NewApp builds most of them (the torrent search, the
// metadata provider, the AniList platform and the direct stream manager are still legacy), so
// internal/host passes New to core as a constructor (core.ConfigOptions.NewPlayback).
type Deps struct {
	Logger              *zerolog.Logger
	WSEventManager      events.WSEventManagerInterface
	Database            *db.Database
	TorrentRepository   *torrent.Repository
	DirectStreamManager *directstream.Manager
	MetadataProviderRef *util.Ref[metadata_provider.Provider]
	PlatformRef         *util.Ref[platform.Platform]
	// Providers builds the debrid provider the settings name (the debrid module).
	Providers debrid.ProviderFactory
	// TrackProbeCacheDir keeps the MKV track lists read by the subtitle-aware auto-select.
	TrackProbeCacheDir string
	// Releases are the releases module's services (nil: streams can't choose a release).
	Releases releases.Releases
}

// Module is the playback module. It has no routes and no background work of its own yet: the
// debrid stream routes are still in internal/handlers.
type Module struct {
	debridClient *debridstream.Repository
}

// New builds the module from its Deps.
func New(deps Deps) *Module {
	return &Module{debridClient: debridstream.NewRepository(&debridstream.NewRepositoryOptions{
		Logger:              deps.Logger,
		WSEventManager:      deps.WSEventManager,
		Database:            deps.Database,
		TorrentRepository:   deps.TorrentRepository,
		DirectStreamManager: deps.DirectStreamManager,
		MetadataProviderRef: deps.MetadataProviderRef,
		PlatformRef:         deps.PlatformRef,
		Providers:           deps.Providers,
		TrackProbeCacheDir:  deps.TrackProbeCacheDir,
		Releases:            deps.Releases,
	})}
}

// DebridClient is the debrid client: the debrid streams and the torrents on the account.
func (m *Module) DebridClient() playback.DebridClient { return m.debridClient }

// InitializeDebridProvider sets the debrid provider from the debrid settings (called each time
// they change). The settings are a legacy model, so this is not part of the contract.
func (m *Module) InitializeDebridProvider(settings *models.DebridSettings) error {
	return m.debridClient.InitializeProvider(settings)
}

// DebridSettings returns the debrid settings the provider was set from.
func (m *Module) DebridSettings() *models.DebridSettings { return m.debridClient.GetSettings() }
