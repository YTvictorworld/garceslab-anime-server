package host

import (
	"context"
	"errors"
	"fmt"
	"seanime/internal/core"
	"seanime/internal/handlers"
	"seanime/internal/modules/security"
	"seanime/internal/shared/eventbus"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// stopTimeout bounds how long the modules may take to stop.
const stopTimeout = 10 * time.Second

// moduleSet is the running modules and the bus they share.
type moduleSet struct {
	logger  zerolog.Logger
	bus     *eventbus.Bus
	modules []Module
	started []Module
	// profiles is the profiles module's middleware (nil: no profiles).
	profiles echo.MiddlewareFunc
	// web are the modules whose routes moved from internal/handlers (S-19 (b)); they are in
	// modules too.
	web *webModules
}

// newModuleSet builds the active modules (from core.App) and the parked features' skeletons, on
// the server's event bus. core.NewApp creates the bus, because the extension bank it builds
// sends its notices through it (refactor step S-18b (c)); the module set closes it on stop. A
// broken module list (two modules with the same name, an empty name) is a programming error and
// stops the server.
func newModuleSet(app *core.App) *moduleSet {
	bus := app.EventBus()
	if bus == nil { // a core.App built by hand (tests), without core.NewApp
		bus = eventbus.New(*app.Logger)
	}
	web := newWebModules(app)
	deps := legacyDeps(app, bus, web.guards())
	mods := append(web.list(), activeModules(deps)...)
	set, err := buildModuleSet(*app.Logger, bus, append(mods, parkedModules()...))
	if err != nil {
		app.Logger.Fatal().Err(err).Msg("host: Invalid module list")
	}
	set.web = web
	if deps.Profiles != nil {
		set.profiles = deps.Profiles.Middleware(security.RequestClientID, security.RequestClientPlatform, deps.ProfilesRuntimeReady)
	}
	return set
}

// routeSetup is what the legacy route setup mounts besides its own routes: the modules' routes
// and the profiles module's middleware.
func (s *moduleSet) routeSetup() handlers.ModuleRoutes {
	mods := handlers.ModuleRoutes{V1: s.routes, Root: s.rootRoutes, Profiles: s.profiles}
	if s.web != nil {
		mods = s.web.routeSetup(mods)
	}
	return mods
}

// buildModuleSet checks the list: every module has a name and no two share one.
func buildModuleSet(logger zerolog.Logger, bus *eventbus.Bus, modules []Module) (*moduleSet, error) {
	seen := make(map[string]bool, len(modules))
	for i, m := range modules {
		if m == nil {
			return nil, fmt.Errorf("module %d is nil", i)
		}
		name := m.Name()
		if name == "" {
			return nil, fmt.Errorf("module %d has no name", i)
		}
		if seen[name] {
			return nil, fmt.Errorf("two modules are called %q", name)
		}
		seen[name] = true
	}
	return &moduleSet{logger: logger, bus: bus, modules: modules}, nil
}

// routes adds every module's routes to the /api/v1 group, in list order, then the web routes of
// the existing modules that moved from internal/handlers (S-19 (b)).
func (s *moduleSet) routes(v1 *echo.Group) {
	for _, m := range s.modules {
		m.Routes(v1)
	}
	if s.web != nil {
		s.web.webRoutes(v1)
	}
}

// rootRoutes adds the routes some modules serve outside /api (the profile avatar images): those
// modules have a RootRoutes method.
func (s *moduleSet) rootRoutes(e *echo.Echo) {
	for _, m := range s.modules {
		if r, ok := m.(interface{ RootRoutes(e *echo.Echo) }); ok {
			r.RootRoutes(e)
		}
	}
}

// start starts the modules in list order. If one fails, the ones already started are stopped
// (in reverse order) and the error says which module failed.
func (s *moduleSet) start(ctx context.Context) error {
	for _, m := range s.modules {
		if err := m.Start(ctx); err != nil {
			stopErr := s.stop()
			return errors.Join(fmt.Errorf("module %s: start: %w", m.Name(), err), stopErr)
		}
		s.started = append(s.started, m)
		if isParked(m) {
			s.logger.Info().Str("module", m.Name()).Msg("host: Module parked")
		} else {
			s.logger.Info().Str("module", m.Name()).Msg("host: Module started")
		}
	}
	return nil
}

// startOrExit starts the modules; a module that can't start stops the server, as a database
// that can't open does in core.NewApp.
func (s *moduleSet) startOrExit() {
	if err := s.start(context.Background()); err != nil {
		s.logger.Fatal().Err(err).Msg("host: Could not start the modules")
	}
}

// stop stops the started modules in reverse start order, then closes the event bus. Every
// module gets its Stop even if another one fails; the errors are logged and returned together.
func (s *moduleSet) stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	var errs []error
	for i := len(s.started) - 1; i >= 0; i-- {
		m := s.started[i]
		if err := m.Stop(ctx); err != nil {
			s.logger.Error().Err(err).Str("module", m.Name()).Msg("host: Module did not stop cleanly")
			errs = append(errs, fmt.Errorf("module %s: stop: %w", m.Name(), err))
		}
	}
	s.started = nil
	s.bus.Close()
	return errors.Join(errs...)
}

// isParked reports whether m is the skeleton of a parked feature (internal/parked): those modules
// have a Parked method that returns true. Their log line says "parked", not "started".
func isParked(m Module) bool {
	p, ok := m.(interface{ Parked() bool })
	return ok && p.Parked()
}
