package host

import (
	"context"
	"seanime/internal/shared/eventbus"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// Module is what internal/host needs from a module: every internal/modules/<m>/module.go
// returns one from its New(deps).
type Module interface {
	// Name is the module's folder name ("episodetags"); unique, used in logs.
	Name() string
	// Routes adds the module's endpoints to the /api/v1 group, which already has the server
	// password, profiles and features middleware. A module must not register a path the legacy
	// handlers still serve.
	Routes(v1 *echo.Group)
	// Start runs after every module's Routes and before the HTTP server answers. It returns
	// quickly: long work goes in goroutines that end when Stop is called. An error stops the
	// startup.
	Start(ctx context.Context) error
	// Stop ends what Start began. Modules stop in reverse start order, before the event bus
	// closes.
	Stop(ctx context.Context) error
}

// Deps is what host hands every module. It grows as modules need more (settings, databases,
// other modules' contracts), always as values passed in, never as globals.
type Deps struct {
	// Logger is the server's logger; a module adds its name with logging.ForModule.
	Logger zerolog.Logger
	// Bus carries the events between modules (see internal/shared/eventbus).
	Bus *eventbus.Bus
}
