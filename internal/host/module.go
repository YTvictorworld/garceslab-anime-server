package host

import (
	"context"
	catalogmodule "seanime/internal/modules/catalog"
	catalog "seanime/internal/modules/catalog/contracts"
	"seanime/internal/modules/catalog/contracts/platform"
	extensionsmodule "seanime/internal/modules/extensions"
	lists "seanime/internal/modules/library/contracts/lists"
	playbackmodule "seanime/internal/modules/playback"
	profilesmodule "seanime/internal/modules/profiles"
	subtranslatemodule "seanime/internal/modules/subtranslate"
	tvupdates "seanime/internal/modules/tvupdates/contracts"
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
	// ActivePlatform returns the AniList platform in use now; the catalog module calls it on
	// every request (legacy.go reads core.App's AnilistPlatformRef).
	ActivePlatform func() platform.Platform
	// Catalog answers what the catalog knows about an anime. activeModules fills it from the
	// catalog module, which it builds first, for the modules after it.
	Catalog catalog.Catalog
	// CatalogCache is the catalog module's AniList cache, opened by core.NewApp through
	// openCatalogCache (nil: none). Only the catalog module gets it.
	CatalogCache *catalogmodule.Cache
	// TVPlayback says who may be watching (the viewer sessions and the playback lane, legacy.go
	// reads them from core.App); the TV updates module refuses an install meanwhile.
	TVPlayback tvupdates.Playback
	// Profiles is the profiles module, built by core.NewApp through openProfiles (nil: none);
	// ProfilesPorts are what its endpoints need from the legacy code (legacy.go).
	Profiles      *profilesmodule.Module
	ProfilesPorts profilesmodule.Ports
	// ProfilesRuntimeReady reports whether core.App has the profiles runtime (the per-profile
	// lists); the profiles middleware tags websockets only then, as before.
	ProfilesRuntimeReady func() bool
	// ProfileLists returns the per-profile lists (the library module's, built by core.NewApp; nil:
	// none) and RefreshCollection refreshes the collection of the profile in ctx: the library
	// module's list routes use them.
	ProfileLists      func() lists.Lists
	RefreshCollection func(ctx context.Context)
	// Playback is the playback module core.NewApp built (refactor step S-15; nil: none) and
	// PlaybackPorts what its routes need from core.App.
	Playback      *playbackmodule.Module
	PlaybackPorts playbackmodule.Ports
	// Extensions is the extensions module core.NewApp built (refactor step S-18b; nil: none) and
	// ExtensionsPorts what its routes need from core.App.
	Extensions      *extensionsmodule.Module
	ExtensionsPorts extensionsmodule.Ports
	// Subtranslate are the automatic subtitle translation module's ports (Garceslab Anime;
	// legacy.go builds them from core.App). activeModules adds the logger, the bus and the data
	// folder; nil ports turn that part off.
	Subtranslate subtranslatemodule.Deps
}
