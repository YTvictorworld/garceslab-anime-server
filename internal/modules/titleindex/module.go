// Package titleindex is the title index module: a local index of anime titles (manami-project's
// anime-offline-database, ODbL) for search as you type, GET /api/v1/search/suggest. Refactor step
// S-09 moved it here from internal/titleindex, core/title_index.go and
// internal/handlers/search_suggest.go; nothing changed for the TV or the web.
//
// The module is flat (see README.md): this file wires it (only internal/host imports it); the
// index and its manager are index.go, manager.go and normalize.go; the suggestion type and the
// Service are in contracts/, the handler in webapi/.
package titleindex

import (
	"context"
	"path/filepath"
	"seanime/internal/modules/titleindex/contracts"
	"seanime/internal/modules/titleindex/webapi"
	"seanime/internal/shared/logging"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// Config is the module's configuration, read by internal/host.
type Config struct {
	// Disabled turns the index off (SEANIME_TITLE_INDEX_DISABLED): no download, empty suggestions.
	Disabled bool
}

// Deps is what the module needs from internal/host.
type Deps struct {
	Logger zerolog.Logger
	// DataDir is the server's data folder; the index is cached in its "title-index" folder.
	DataDir string
	// IsOffline reports whether the server is offline (no downloads then).
	IsOffline func() bool
	Config    Config
}

// Module is the title index module.
type Module struct {
	logger   zerolog.Logger
	disabled bool
	manager  *Manager
	handler  *webapi.Handler
}

// New builds the module. The index loads and refreshes in Start.
func New(deps Deps) *Module {
	logger := logging.ForModule(deps.Logger, "titleindex")
	m := &Module{logger: logger, disabled: deps.Config.Disabled}
	if !m.disabled {
		m.manager = NewManager(Options{
			Dir:       filepath.Join(deps.DataDir, "title-index"),
			Logger:    &m.logger,
			IsOffline: deps.IsOffline,
		})
	}
	// Disabled: no manager, the handler answers an empty list.
	var service contracts.Service
	if m.manager != nil {
		service = m.manager
	}
	m.handler = webapi.NewHandler(service)
	return m
}

// Name is the module's folder name.
func (m *Module) Name() string { return "titleindex" }

// Routes adds GET /api/v1/search/suggest (public: profiles.IsPublicRoute lists it).
func (m *Module) Routes(v1 *echo.Group) { m.handler.Routes(v1) }

// Start loads the cached database and refreshes it in the background (weekly).
func (m *Module) Start(context.Context) error {
	if m.manager == nil {
		m.logger.Info().Msg("titleindex: Disabled, search suggestions fall back to AniList")
		return nil
	}
	m.manager.Start()
	return nil
}

// Stop ends the background refresh (an ongoing download is cancelled).
func (m *Module) Stop(context.Context) error {
	if m.manager != nil {
		m.manager.Stop()
	}
	return nil
}

// Service returns the module's search (nil when the index is disabled).
func (m *Module) Service() contracts.Service {
	if m.manager == nil {
		return nil
	}
	return m.manager
}
