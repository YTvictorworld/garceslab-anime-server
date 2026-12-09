// Package episodetags tags anime episodes as canon, filler or recap, from MyAnimeList data
// served by Jikan-compatible APIs (Tenrai, jikan-edge, Jikan): GET
// /api/v1/anime/episode-tags/{id}. Garceslab Anime code (docs/features/episode-tags.md).
//
// This file wires the module (only internal/host imports it): New builds the adapters of
// infrastructure/ (jikan: the providers; filecache: the disk cache), the use cases of
// application/ and the handlers of webapi/. Other modules use it only through contracts/.
package episodetags

import (
	"context"
	"os"
	"path/filepath"
	"seanime/internal/modules/episodetags/application"
	"seanime/internal/modules/episodetags/contracts"
	"seanime/internal/modules/episodetags/infrastructure/filecache"
	"seanime/internal/modules/episodetags/infrastructure/jikan"
	"seanime/internal/modules/episodetags/webapi"
	"seanime/internal/shared/logging"
	"strconv"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

const (
	// DisableEnvVar turns the feature off (every response is "unavailable").
	DisableEnvVar = "SEANIME_EPISODE_TAGS_DISABLED"
	// ProvidersEnvVar sets the providers and their order, see jikan.ParseProviders.
	ProvidersEnvVar = "SEANIME_EPISODE_TAGS_PROVIDERS"
)

// Deps is what the module needs from internal/host.
type Deps struct {
	// Logger is the server's logger; the module adds "module":"episodetags" to its lines.
	Logger zerolog.Logger
	// DataDir is the server's data folder. The cache is global (not per profile): one JSON
	// file per MAL anime in <DataDir>/episode-tags.
	DataDir string
	// IsOffline reports whether the server is in offline mode (no fetches then).
	IsOffline func() bool
	// Catalog gives the MyAnimeList id and the status of an AniList anime.
	Catalog application.Catalog
}

// Module is the episode tags module (a host.Module).
type Module struct {
	// manager is nil when the feature is disabled.
	manager *application.Manager
	service *application.Service
	api     *webapi.Handler
}

// New builds the module. SEANIME_EPISODE_TAGS_DISABLED=true turns it off;
// SEANIME_EPISODE_TAGS_PROVIDERS picks the providers and their order. Nothing runs until Start.
func New(deps Deps) *Module {
	logger := logging.ForModule(deps.Logger, "episodetags")
	m := &Module{}
	if disabled() {
		logger.Info().Msg("episodetags: Disabled, episode cards show no canon/filler tags")
	} else {
		providers, skipped := jikan.ParseProviders(os.Getenv(ProvidersEnvVar))
		if len(skipped) > 0 {
			logger.Warn().Strs("skipped", skipped).Msgf("episodetags: Unknown entries in %s", ProvidersEnvVar)
		}
		m.manager = application.NewManager(application.Options{
			Logger:    &logger,
			Fetcher:   jikan.NewPool(providers, &logger),
			Cache:     filecache.New(filepath.Join(deps.DataDir, "episode-tags")),
			IsOffline: deps.IsOffline,
		})
	}
	m.service = application.NewService(deps.Catalog, m.manager)
	m.api = webapi.NewHandler(m.service)
	return m
}

// disabled reports whether the feature was turned off with DisableEnvVar.
func disabled() bool {
	v, _ := strconv.ParseBool(os.Getenv(DisableEnvVar))
	return v
}

// Name is the module's name in logs.
func (m *Module) Name() string { return "episodetags" }

// Routes adds the module's endpoint to the /api/v1 group. It is public: profiles.IsPublicRoute
// lists it (no user data).
func (m *Module) Routes(v1 *echo.Group) {
	v1.GET("/anime/episode-tags/:id", m.api.HandleGetAnimeEpisodeTags)
}

// Start runs the background fetcher (nothing when the feature is disabled).
func (m *Module) Start(context.Context) error {
	if m.manager != nil {
		m.manager.Start()
	}
	return nil
}

// Stop ends the background fetcher; a fetch in progress is cancelled.
func (m *Module) Stop(context.Context) error {
	if m.manager != nil {
		m.manager.Stop()
	}
	return nil
}

// Service is what other modules may use.
func (m *Module) Service() contracts.Service { return m.service }
