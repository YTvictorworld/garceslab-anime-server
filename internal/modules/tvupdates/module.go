// Package tvupdates is the TV updates module: the server's proxy to an optional, self-hosted TV
// app updater (docs/features/tv-updates.md). Refactor step S-09 moved it here from
// internal/tvupdates and internal/handlers/tv_updates.go; nothing changed for the TV or the web.
//
// This file wires the module (only internal/host imports it). The service is tvupdates.go; the
// answers and the ports are in contracts/, the handlers in webapi/.
package tvupdates

import (
	"context"
	"seanime/internal/modules/tvupdates/contracts"
	"seanime/internal/modules/tvupdates/webapi"
	"seanime/internal/shared/logging"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// Config is the updater set by the environment, read by internal/host
// (SEANIME_TV_UPDATER_URL, SEANIME_TV_UPDATER_TOKEN, SEANIME_TV_UPDATER_TOKEN_FILE). Set, a value
// wins over the one saved from the web.
type Config struct {
	URL       string
	Token     string
	TokenFile string
}

// Deps is what the module needs from internal/host.
type Deps struct {
	Logger zerolog.Logger
	// DataDir holds tv-updates.json (the settings saved from the web).
	DataDir string
	Config  Config
	// Playback says who may be watching: an install is refused meanwhile.
	Playback contracts.Playback
}

// Module is the TV updates module.
type Module struct {
	service *Service
	handler *webapi.Handler
}

// New loads the saved settings and the environment's. Nothing is contacted until a client asks
// for the status.
func New(deps Deps) *Module {
	logger := logging.ForModule(deps.Logger, "tvupdates")
	cfg := deps.Config
	svc := NewService(Options{
		DataDir: deps.DataDir,
		Logger:  &logger,
		Getenv: func(key string) string {
			switch key {
			case EnvURL:
				return cfg.URL
			case EnvToken:
				return cfg.Token
			case EnvTokenFile:
				return cfg.TokenFile
			}
			return ""
		},
	})
	if svc.Configured() {
		logger.Info().Msg("tvupdates: TV updater configured")
	}
	return &Module{service: svc, handler: webapi.NewHandler(svc, deps.Playback)}
}

// Name is the module's folder name.
func (m *Module) Name() string { return "tvupdates" }

// Routes adds the /api/v1/tv-updates routes (they need a profile when profiles are enforced, as
// before).
func (m *Module) Routes(v1 *echo.Group) { m.handler.Routes(v1) }

// Start does nothing: the module has no background work.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing.
func (m *Module) Stop(context.Context) error { return nil }

// Service returns the module's service.
func (m *Module) Service() contracts.Service { return m.service }
