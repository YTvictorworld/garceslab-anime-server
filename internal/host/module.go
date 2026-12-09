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
// other modules' contracts), always as values passed in, never as globals. activeModules
// (modules.go) gives each module only the fields it uses, in the module's own Deps.
type Deps struct {
	// Logger is the server's logger; a module adds its name with logging.ForModule.
	Logger zerolog.Logger
	// Bus carries the events between modules (see internal/shared/eventbus).
	Bus *eventbus.Bus
	// DataDir is the server's data folder (the -datadir flag, SEANIME_DATA_DIR or the default).
	// A module keeps its files in a subfolder.
	DataDir string
	// IsOffline reports whether the server is in offline mode; it can change while it runs.
	IsOffline func() bool
	// Catalog answers what the catalog knows about an anime. Until the catalog module exists
	// (refactor step S-17), legacy.go reads it from core.App's AniList platform.
	Catalog Catalog
}

// Catalog is the stand-in for the contracts of the future catalog module (PLAN §4.7 bis: a
// module asks the owner of the data through its contracts). Modules declare the same method in
// their own ports (e.g. episodetags' application.Catalog), so they don't import host.
type Catalog interface {
	// MalID returns the MyAnimeList id of an AniList anime (0 when it has none or isn't found)
	// and its AniList status ("RELEASING", "FINISHED", ...; "" when unknown).
	MalID(ctx context.Context, mediaID int) (malID int, status string, err error)
}
