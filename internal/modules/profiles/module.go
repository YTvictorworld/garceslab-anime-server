// Package profiles is the profiles module: the local profiles, their PINs and session tokens,
// the middleware that resolves the profile of every request, the per-profile settings, the
// single relayed playback lane, the viewer sessions of phase 2, the websocket tags that route
// events per profile, the profile export and the profile endpoints (see README.md; refactor step
// S-12 moved it here from internal/profiles and internal/handlers).
//
// This file wires the module (only internal/host imports it): New builds the adapters of
// infrastructure/ on profiles.db, which internal/host opens and passes in Deps, and the use cases
// of application/. Other code uses the module only through contracts/.
package profiles

import (
	"context"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/modules/profiles/application/avatars"
	appsessions "seanime/internal/modules/profiles/application/sessions"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/contracts/sessions"
	"seanime/internal/modules/profiles/infrastructure/profilews"
	"seanime/internal/modules/profiles/infrastructure/settings"
	"seanime/internal/modules/profiles/infrastructure/sqlite"
	"seanime/internal/modules/profiles/infrastructure/store"
	"seanime/internal/modules/profiles/webapi"
	"seanime/internal/shared/sqlitex"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// Config is the module's configuration, read from the environment by internal/host (ConfigFrom).
type Config struct {
	// Enforce makes user-data routes answer 401 PROFILE_REQUIRED without a profile
	// (SEANIME_PROFILES_ENFORCE).
	Enforce bool
	// Viewers sizes the viewer sessions (SEANIME_MAX_VIEWERS, SEANIME_VIEWER_IDLE_TIMEOUT,
	// SEANIME_VIEWER_DISCONNECT_GRACE); zero values take the defaults.
	MaxViewers            int
	ViewerIdleTimeout     time.Duration
	ViewerDisconnectGrace time.Duration
}

// ConfigFrom reads the module's environment variables with getenv (os.Getenv outside tests).
func ConfigFrom(getenv func(string) string) Config {
	enforce, _ := strconv.ParseBool(strings.TrimSpace(getenv(profiles.EnforceEnvVar)))
	o := appsessions.OptionsFrom(getenv)
	return Config{Enforce: enforce, MaxViewers: o.Max, ViewerIdleTimeout: o.IdleTimeout, ViewerDisconnectGrace: o.DisconnectGrace}
}

// Deps is what the module needs from internal/host.
type Deps struct {
	Logger *zerolog.Logger
	// DB is profiles.db, opened (with its schema) by internal/host.
	DB *sqlitex.DB
	// Events is the websocket event manager: the viewer sessions' per-client events and the
	// per-profile event routing go through it.
	Events events.WSEventManagerInterface
	Config Config
}

// Module is the profiles module.
type Module struct {
	logger   *zerolog.Logger
	service  *sqlite.Service
	settings *settings.Store
	viewers  *appsessions.Registry
	tags     *profilews.Tags
	events   events.WSEventManagerInterface
	laneWS   *profilews.ProfileWS
	handler  *webapi.Handler
}

// New builds the module on profiles.db. It fails if the avatar catalog is broken or the token
// secret can't be read or created: running without the profile store would mix user data.
func New(deps Deps) (*Module, error) {
	logger := deps.Logger
	if logger == nil {
		l := zerolog.Nop()
		logger = &l
	}
	catalog, err := avatars.Load()
	if err != nil {
		return nil, err
	}
	svc, err := sqlite.New(deps.DB, sqlite.Options{Avatars: catalog, Enforce: deps.Config.Enforce, Logger: logger})
	if err != nil {
		return nil, err
	}
	viewers := appsessions.New(appsessions.Options{
		Max:             deps.Config.MaxViewers,
		IdleTimeout:     deps.Config.ViewerIdleTimeout,
		DisconnectGrace: deps.Config.ViewerDisconnectGrace,
		Events:          deps.Events,
	})
	// #397: the tags forget the clients that are gone (no websocket, not seen for a day).
	var connected func() []string
	if deps.Events != nil {
		connected = deps.Events.GetClientIds
	}
	tags := profilews.NewTagsWith(connected, nil)
	// The server-side players' "broadcasts" reach only the devices of the lane owner's profile.
	laneWS := profilews.New(deps.Events, tags, svc.Lane().OwnerID)
	laneWS.BroadcastWithoutProfile = true
	store := settings.NewStore(deps.DB)
	m := &Module{logger: logger, service: svc, settings: store, viewers: viewers, tags: tags, events: deps.Events, laneWS: laneWS}
	m.handler = webapi.NewHandler(webapi.Deps{
		Service: svc, Lane: svc.Lane(), Viewers: viewers, Tags: tags, Settings: store, Avatars: catalog,
	})
	logger.Info().Bool("enforce", svc.Enforced()).Msg("profiles: Profiles database ready")
	return m, nil
}

// Service is the profile manager.
func (m *Module) Service() profiles.Service { return m.service }

// Lane is the single relayed playback lane.
func (m *Module) Lane() profiles.PlaybackLane { return m.service.Lane() }

// Tags maps websocket connections to profiles.
func (m *Module) Tags() profiles.ConnectionTags { return m.tags }

// Viewers are the viewer sessions of phase 2.
func (m *Module) Viewers() sessions.Registry { return m.viewers }

// Settings is the per-profile settings store (its methods use the legacy settings models, so the
// legacy code holds it through its own interface).
func (m *Module) Settings() *settings.Store { return m.settings }

// ProfileWS returns an event manager whose broadcasts reach only one profile's devices.
func (m *Module) ProfileWS(profileID int64) events.WSEventManagerInterface {
	return profilews.ForProfile(m.events, m.tags, profileID)
}

// LaneWS is the event manager of the server-side players: their broadcasts reach only the
// devices of the profile that owns the relayed lane.
func (m *Module) LaneWS() events.WSEventManagerInterface { return m.laneWS }

// Hooks are the per-profile parts of the global routes (a profile's own settings fields, theme
// and torrent auto-select, the websocket's profile tag), which the other modules' routes call
// through their ProfileHooks ports.
type (
	Hooks     = webapi.Hooks
	HooksDeps = webapi.HooksDeps
	HooksApp  = webapi.HooksApp
)

// NewHooks builds the profile hooks of m (m may be nil: a server without profiles, whose hooks
// do nothing); status builds the server status a per-profile settings change answers with.
func NewHooks(m *Module, app HooksApp, status func(c echo.Context) any) *Hooks {
	deps := HooksDeps{App: app, Status: status}
	if m != nil {
		deps.Settings = m.settings
		deps.Tags = m.tags
	}
	return webapi.NewHooks(deps)
}

// SetPorts gives the profile endpoints what they need from the rest of the server (internal/host,
// once the legacy core.App exists).
func (m *Module) SetPorts(p webapi.Ports) { m.handler.SetPorts(p) }

// Middleware resolves the profile of each request (header, cookie or, on /events, ?profile=),
// tags the client's websocket with it and counts the request for its viewer session. clientID
// and platform read the legacy client identity middleware's values. runtimeOn reports whether
// the server has the per-profile lists (the profiles runtime): without them no connection is
// tagged, as before.
func (m *Module) Middleware(clientID, platform func(c echo.Context) string, runtimeOn func() bool) echo.MiddlewareFunc {
	return webapi.Middleware(m.service, m.service.Lane(), webapi.MiddlewareConfig{
		ClientID: clientID,
		Platform: platform,
		OnProfile: func(clientID string, profileID int64) {
			// Tag the client's websocket with its profile (plan §3.7.1).
			if runtimeOn != nil && runtimeOn() {
				m.tags.Tag(clientID, profileID)
				m.viewers.Touch(clientID) // phase 2: the idle timeout counts from the last request
			}
		},
	})
}

// Name is the module's folder name.
func (m *Module) Name() string { return "profiles" }

// Routes adds the profile routes (/api/v1/profiles..., /api/v1/avatars).
func (m *Module) Routes(v1 *echo.Group) { m.handler.Routes(v1) }

// RootRoutes adds the avatar images (/profile-avatars/<file>), outside /api.
func (m *Module) RootRoutes(e *echo.Echo) { m.handler.RootRoutes(e) }

// Start purges the expired trash now and every few hours until Stop.
func (m *Module) Start(context.Context) error {
	m.service.StartPurgeLoop()
	return nil
}

// Stop ends the purge loop. profiles.db is internal/host's: it closes it.
func (m *Module) Stop(context.Context) error { return m.service.Close() }

// Ports are what the profile endpoints need from the rest of the server (see webapi.Ports).
type Ports = webapi.Ports

// ProfilesDBSchema is the module's versioned migrations in profiles.db (refactor step S-20).
// internal/host runs it first, then the library's and the catalog's. others are the statements
// of the library's and the catalog's tables in the file's old list (their ProfilesDBLegacyTables),
// which its version 1 runs on a file made before S-20. viewerDefaults returns the server's values
// of the per-profile settings, which its version 3 copies into every profile once (#101; see
// ViewerDefaults); nil copies nothing.
func ProfilesDBSchema(others ProfilesDBOtherTables, viewerDefaults func() *settings.ProfileSettings) sqlitex.ModuleSchema {
	return sqlite.Schema(others, viewerDefaults)
}

// ViewerDefaults are the server's values of every per-profile field, read from the global, debrid
// and torrent streaming settings (nil ones are skipped): what a new profile starts with, and what
// every existing profile got once when these settings became per profile (#101).
func ViewerDefaults(global *models.Settings, debrid *models.DebridSettings, ts *models.TorrentstreamSettings) *settings.ProfileSettings {
	return settings.ViewerDefaults(global, debrid, ts)
}

// ProfilesDBOtherTables are the other modules' statements in profiles.db's old list.
type ProfilesDBOtherTables = store.OtherTables

// ProfilesDBPath returns the path of profiles.db in dataDir (creating the folder), or
// sqlitex.Memory for an empty dataDir (tests).
func ProfilesDBPath(dataDir string) (string, error) {
	return store.Path(dataDir)
}

// ProfilesDBConnOptions are profiles.db's connection options; they never change.
func ProfilesDBConnOptions() sqlitex.Options {
	return store.ConnOptions()
}
