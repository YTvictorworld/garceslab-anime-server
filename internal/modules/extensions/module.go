// Package extensions is the extensions module: the extension repository (installing, loading and
// listing the JavaScript extensions and plugins), the plugin API (application/plugin, with its UI
// and prompts; since S-18b (b)), the JavaScript runtime and its bindings (application/gojaruntime
// and application/gojabindings) and the extension bank on the event bus (application/bank; since
// S-18b (c)), the plugins' storage table (infrastructure/sqlite) and the extension routes,
// refactor step S-18b (see README.md). The module creates the server's hook manager (S-18b (d));
// its type is contracts/hook (was internal/hook until S-18b (e)).
//
// This file wires the module (only internal/host imports it): New builds the extension repository
// from what host passes in Deps, with the plugin app context that core gives the app's modules
// through SetPluginModules. Other code uses the module only through contracts/.
package extensions

import (
	"context"
	"seanime/internal/events"
	"seanime/internal/modules/extensions/application/bank"
	extension_repo "seanime/internal/modules/extensions/application/extensionrepo"
	"seanime/internal/modules/extensions/application/plugin"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/modules/extensions/infrastructure/sqlite"
	"seanime/internal/modules/extensions/webapi"
	"seanime/internal/shared/eventbus"
	"seanime/internal/util"
	"seanime/internal/util/filecache"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

// Deps is what the module needs. core.NewApp builds them (and shares the module's extension bank
// with the catalog's platforms and metadata provider), so internal/host passes New to core as a
// constructor (core.ConfigOptions.NewExtensions).
type Deps struct {
	Logger *zerolog.Logger
	// ExtensionDir is the folder of the installed extensions (one JSON file each).
	ExtensionDir   string
	WSEventManager events.WSEventManagerInterface
	// FileCacher keeps the extension and plugin settings and the extensions' user config.
	FileCacher *filecache.Cacher
	// Bus is the server's event bus: the extension bank sends its change notices through it.
	Bus *eventbus.Bus
}

// Ports are what the module's routes need from legacy code (the request checks of
// internal/handlers and core.App's features). core.NewApp builds the module before core.App is
// complete, so internal/host sets them afterwards (SetPorts).
type Ports = webapi.Ports

// Module is the extensions module. Its routes are the extension routes; its only background work
// is the repository's update check, which core stops on cleanup (Repository().Close), as before.
type Module struct {
	// bankRef is the extension bank (the loaded extensions), which the rest of the server reads
	// through the contract.
	bankRef *util.Ref[extension.UnifiedBank]
	// hooks is the server's hook manager (the plugin hooks), which the module creates and core
	// passes to every place that triggers a hook (S-18b (d); it was the package-level global of
	// internal/hook, now contracts/hook).
	hooks          hook.Manager
	repository     *extension_repo.Repository
	wsEventManager events.WSEventManagerInterface
	handler        *webapi.Handler
}

// New builds the module: the hook manager, the extension bank on the server's event bus and the
// extension repository on the extension folder.
func New(deps Deps) *Module {
	bankRef := util.NewRef[extension.UnifiedBank](bank.New(deps.Bus))
	hooks := hook.NewHookManager(hook.NewHookManagerOptions{Logger: deps.Logger})
	return &Module{
		bankRef: bankRef,
		hooks:   hooks,
		repository: extension_repo.NewRepository(&extension_repo.NewRepositoryOptions{
			Logger:           deps.Logger,
			ExtensionDir:     deps.ExtensionDir,
			WSEventManager:   deps.WSEventManager,
			FileCacher:       deps.FileCacher,
			HookManager:      hooks,
			ExtensionBankRef: bankRef,
			PluginDataStore:  sqlite.PluginDataStore{},
		}),
		wsEventManager: deps.WSEventManager,
	}
}

// Repository is the extension repository, through the module's contract.
func (m *Module) Repository() extension.Repository { return m.repository }

// HookManager is the server's hook manager: the plugins bind their hooks to it, and the code that
// triggers a hook is given it (core passes it on).
func (m *Module) HookManager() hook.Manager { return m.hooks }

// ExtensionBankRef is the extension bank, through the contract (extension.UnifiedBank).
func (m *Module) ExtensionBankRef() *util.Ref[extension.UnifiedBank] { return m.bankRef }

// PluginModules are the app's modules and actions the plugin API uses (the fields of its plugin
// app context), with the types of their action groups. Core gives them through internal/host
// (SetPluginModules); a nil field leaves the value as it is.
type (
	PluginModules          = plugin.AppContextModules
	PluginAuthActions      = plugin.AuthActions
	PluginAnilistActions   = plugin.AnilistActions
	PluginSettingsActions  = plugin.SettingsActions
	PluginExtensionActions = plugin.ExtensionActions
)

// SetPluginModules gives the plugin API the app's modules (the repository's plugin app context,
// which was the package-level plugin.GlobalAppContext before refactor step S-18b).
func (m *Module) SetPluginModules(modules PluginModules) {
	m.repository.PluginContext().SetModulesPartial(modules)
}

// ClientEvents is the handler of the events the clients send over the event websocket (the
// plugins' UI and the web views), which internal/host gives the system module.
func (m *Module) ClientEvents() func(event *events.WebsocketClientEvent) {
	return webapi.ClientEvents(m.wsEventManager)
}

// SetPorts sets the ports of the module's routes; call it before Routes.
func (m *Module) SetPorts(ports Ports) {
	m.handler = webapi.NewHandler(m.repository, m.wsEventManager, ports)
}

// Name is the module's folder name.
func (m *Module) Name() string { return "extensions" }

// Routes adds the extension routes (nothing before SetPorts).
func (m *Module) Routes(v1 *echo.Group) {
	if m.handler != nil {
		m.handler.Routes(v1)
	}
}

// Start does nothing: core loads the extensions at startup (custom sources first, then the others
// in the background), as before.
func (m *Module) Start(context.Context) error { return nil }

// Stop does nothing: core's cleanup stops the update check.
func (m *Module) Stop(context.Context) error { return nil }
