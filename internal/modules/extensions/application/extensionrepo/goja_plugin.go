package extension_repo

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"seanime/internal/events"
	goja_bindings "seanime/internal/modules/extensions/application/gojabindings"
	goja_runtime "seanime/internal/modules/extensions/application/gojaruntime"
	gojautil "seanime/internal/modules/extensions/application/gojautil"
	"seanime/internal/modules/extensions/application/plugin"
	plugin_ui "seanime/internal/modules/extensions/application/plugin/ui"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/security"
	"seanime/internal/util"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
	"github.com/rs/zerolog"
)

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Load Plugin
//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (r *Repository) loadPluginExtension(ext *extension.Extension) (err error) {
	defer util.HandlePanicInModuleWithError("extension_repo/loadPluginExtension", &err)

	_, gojaExt, err := NewGojaPlugin(ext, ext.Language, r.logger, r.gojaRuntimeManager, r.wsEventManager, r.pluginContext, func(reason string) {
		r.invalidateExtension(ext.ID, reason)
	})
	if err != nil {
		return err
	}

	// Add the extension to the map
	retExt := extension.NewPluginExtension(ext)
	r.extensionBankRef.Get().Set(ext.ID, retExt)
	r.setGojaExtension(ext.ID, gojaExt)

	return
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
// Plugin
//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

type GojaPlugin struct {
	ext             *extension.Extension
	logger          *zerolog.Logger
	pool            *goja_runtime.Pool
	runtimeManager  *goja_runtime.Manager
	sharedModules   *sharedModules
	store           *plugin.Store[string, any]
	storage         *plugin.Storage // guarded by storageMu
	storageMu       sync.Mutex
	ui              *plugin_ui.UI
	scheduler       *gojautil.Scheduler
	loader          *goja.Runtime
	unbindHookFuncs []func() // guarded by hooksMu
	hooksMu         sync.Mutex
	// Garceslab Anime (#271): interrupted makes ClearInterrupt run once, also when the plugin is
	// unloaded and its UI crashes at the same time; unloaded is closed when it runs, so the
	// goroutine waiting for the UI to crash ends after a normal unload too.
	interrupted    atomic.Bool
	unloaded       chan struct{}
	wsEventManager events.WSEventManagerInterface
	// appContext is the plugin app context the plugin's APIs are bound from (the repository's).
	appContext plugin.AppContext
}

func (p *GojaPlugin) GetExtension() *extension.Extension {
	return p.ext
}

func (p *GojaPlugin) ListAnimeEntryEpisodeTabs() []*plugin_ui.EpisodeTabItem {
	if p.ui == nil {
		return nil
	}
	return p.ui.ListAnimeEntryEpisodeTabs()
}

func (p *GojaPlugin) PutVM(vm *goja.Runtime) {
	p.pool.Put(vm)
}

// ClearInterrupt stops the UI VM and other modules.
// It is called when the extension is unloaded.
func (p *GojaPlugin) ClearInterrupt() {
	if !p.interrupted.CompareAndSwap(false, true) {
		return
	}
	close(p.unloaded)

	p.logger.Debug().Msg("plugin: Interrupting plugin")
	// Unload the UI (this stops the scheduler)
	if p.ui != nil {
		p.ui.Unload(false)
	} else if p.scheduler != nil {
		// Garceslab Anime (#271): a plugin that failed to load before it had a UI
		p.scheduler.Stop()
	}
	// Clear the interrupt
	if p.loader != nil {
		p.loader.ClearInterrupt()
	}
	// Stop the store
	if p.store != nil {
		p.store.Stop()
	}
	// Delete the plugin pool (Garceslab Anime (#271): only if this plugin has one. (#285): only
	// this load's pool; the pool of the plugin's next load, already registered under the same ID,
	// stays. Before the storage stops, so no hook starts on this load once its storage is gone)
	if p.runtimeManager != nil && p.pool != nil {
		p.runtimeManager.DeletePool(p.ext.ID, p.pool)
	}
	// Stop the storage
	if storage := p.getStorage(); storage != nil {
		storage.Stop()
	}
	p.hooksMu.Lock()
	unbindHookFuncs := p.unbindHookFuncs
	p.unbindHookFuncs = nil
	p.hooksMu.Unlock()
	p.logger.Debug().Msgf("plugin: Unbinding hooks (%d)", len(unbindHookFuncs))
	// Unbind all hooks
	for _, unbindHookFunc := range unbindHookFuncs {
		unbindHookFunc()
	}
	// Run garbage collection
	// runtime.GC()
	p.logger.Debug().Msg("plugin: Interrupted plugin")
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func NewGojaPlugin(
	ext *extension.Extension,
	language extension.Language,
	mLogger *zerolog.Logger,
	runtimeManager *goja_runtime.Manager,
	wsEventManager events.WSEventManagerInterface,
	appContext plugin.AppContext,
	onCrash func(reason string),
) (_ *GojaPlugin, _ GojaExtension, err error) {
	logger := new(mLogger.With().Str("id", ext.ID).Logger())

	// Garceslab Anime (#271): a plugin that fails to load (its code or its init throws, or it
	// panics) is unloaded like any other: its UI and scheduler stop, its hook VM pool is deleted
	// and the hooks its init registered before failing are unbound. They used to stay, running
	// on every event, and the next load of the plugin reused the dead plugin's pool. Registered
	// before the panic handler, so it runs after it.
	var p *GojaPlugin
	loaded := false
	defer func() {
		if !loaded && p != nil {
			p.ClearInterrupt()
		}
	}()
	// Garceslab Anime (#285): a panic is a failed load: it returns an error (it returned nil, nil,
	// nil, and the caller registered a nil plugin as loaded).
	defer util.HandlePanicInModuleThen("extension_repo/NewGojaPlugin", func() {
		logger.Error().Msg("extensions: Failed to create Goja plugin")
		err = errors.New("the plugin crashed while loading, please report this issue")
	})

	logger.Trace().Msg("extensions: Loading plugin")

	// 1. Create a new plugin instance
	p = &GojaPlugin{
		ext:             ext,
		logger:          logger,
		runtimeManager:  runtimeManager,
		sharedModules:   newSharedModules(),
		store:           plugin.NewStore[string, any](nil), // Create a store (must be stopped when unloading)
		scheduler:       gojautil.NewScheduler(),           // Create a scheduler (must be stopped when unloading)
		ui:              nil,                               // To be initialized
		loader:          goja.New(),                        // To be initialized
		unbindHookFuncs: []func(){},
		unloaded:        make(chan struct{}),
		wsEventManager:  wsEventManager,
		appContext:      appContext,
	}

	// 2. Create a new loader for the plugin
	// Bind shared APIs to the loader
	ShareBinds(p.loader, runtimeManager.RuntimeLock(p.loader), logger, ext, wsEventManager, appContext)
	BindUserConfig(p.loader, ext, logger)
	p.sharedModules.Bind(p.loader, true)
	// Bind hooks to the loader
	p.bindHooks()

	// 3. Convert the payload to JavaScript if necessary
	source := ext.Payload
	if language == extension.LanguageTypescript {
		source, err = JSVMTypescriptToJS(ext.Payload)
		if err != nil {
			logger.Error().Err(err).Msg("extensions: Failed to convert typescript")
			return nil, nil, err
		}
	}

	// 4. Create a new pool for the plugin hooks (must be deleted when unloading)
	p.pool, err = runtimeManager.NewPrivatePool(ext.ID, func() *goja.Runtime {
		runtime := goja.New()
		// Garceslab Anime (#154): a hook runtime is owned through its lock (held by the hook
		// that borrowed it, see goja_runtime.Manager.Run), so its callbacks go through its own
		// queue, not through the UI scheduler. (S-18b (e): the runtime manager's lock of the
		// runtime, given to the bindings; it was gojautil.RuntimeLock.)
		lock := runtimeManager.RuntimeLock(runtime)
		ShareBinds(runtime, lock, logger, ext, wsEventManager, appContext)
		goja_bindings.BindFetch(ext.ID, runtime, lock, ext.Plugin.Permissions.GetNetworkAccessAllowedDomains())
		BindUserConfig(runtime, ext, logger)
		p.sharedModules.Bind(runtime, false)
		p.BindPluginAPIs(runtime, logger, gojautil.NewRuntimeQueue(lock, p.scheduler), lock)
		return runtime
	})
	if err != nil {
		return nil, nil, err
	}

	//////// UI

	// 5. Create a new VM for the UI (The UI uses a single VM instead of a pool in order to share state)
	// (must be interrupted when unloading)
	uiVM := goja.New()
	uiVM.SetParserOptions(parser.WithDisableSourceMaps)
	// Bind shared APIs
	ShareBinds(uiVM, runtimeManager.RuntimeLock(uiVM), logger, ext, wsEventManager, appContext)
	// Garceslab Anime (#154): the UI runtime is owned by its scheduler, so fetch settles its
	// promises with scheduler jobs (BindFetch would run them under the runtime's lock, at the
	// same time as the scheduler's jobs).
	goja_bindings.BindFetchScheduled(ext.ID, uiVM, p.scheduler, ext.Plugin.Permissions.GetNetworkAccessAllowedDomains())
	// Same for ChromeDP, which ShareBinds bound without a scheduler.
	goja_bindings.BindChromeDPWithScheduler(uiVM, p.scheduler)
	BindUserConfig(uiVM, ext, logger)
	p.sharedModules.Bind(uiVM, false)
	// Bind the store to the UI VM (owned by the UI scheduler)
	p.BindPluginAPIs(uiVM, logger, p.scheduler, nil)
	// Create a new UI instance
	p.ui = plugin_ui.NewUI(plugin_ui.NewUIOptions{
		Extension:  ext,
		Logger:     logger,
		VM:         uiVM,
		WSManager:  wsEventManager,
		Scheduler:  p.scheduler,
		Store:      p.store,
		Storage:    p.getStorage(),
		OnCrash:    onCrash,
		AppContext: appContext,
	})

	// Garceslab Anime (#271): a normal unload stops the UI without closing Destroyed (it calls
	// Unload(false)), so this goroutine also ends when the plugin is unloaded.
	go func() {
		select {
		case <-p.ui.Destroyed():
			p.logger.Warn().Msg("plugin: UI interrupted, interrupting plugin")
			p.ClearInterrupt()
		case <-p.unloaded:
		}
	}()

	// 6. Bind the UI API to the loader so the plugin can register a new UI
	//	$ui.register(callback)
	uiObj := p.loader.NewObject()
	_ = uiObj.Set("register", p.ui.Register)
	_ = p.loader.Set("$ui", uiObj)

	// 7. Load the plugin source code in the VM (nothing will execute)
	_, err = p.loader.RunString(source)
	if err != nil {
		logger.Error().Err(err).Msg("extensions: Failed to load plugin")
		return nil, nil, err
	}

	// 8. Get and call the init function to actually run the plugin
	if initFunc := p.loader.Get("init"); initFunc != nil && initFunc != goja.Undefined() {
		_, err = p.loader.RunString("init();")
		if err != nil {
			logger.Error().Err(err).Msg("extensions: Failed to run plugin")
			return nil, nil, fmt.Errorf("failed to run plugin: %w", err)
		}
		logger.Debug().Msg("extensions: Plugin initialized")
	}

	loaded = true
	return p, p, nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// Garceslab Anime (#271): the hook pool creates runtimes (and binds their storage) on the
// goroutine of the hook that needs one, at the same time as other hooks and as an unload. The
// storage of every runtime shares the plugin's state, so the plugin keeps the first one, to stop
// that state when it unloads.
func (p *GojaPlugin) setStorage(storage *plugin.Storage) {
	p.storageMu.Lock()
	defer p.storageMu.Unlock()
	if p.storage == nil {
		p.storage = storage
	}
}

func (p *GojaPlugin) getStorage() *plugin.Storage {
	p.storageMu.Lock()
	defer p.storageMu.Unlock()
	return p.storage
}

// BindPluginAPIs adds plugin-specific APIs
//
// Garceslab Anime (#154): scheduler runs the callbacks of these APIs on vm: the UI scheduler for
// the UI runtime, the runtime's own RuntimeQueue for a hook pool runtime. vmLock is the
// runtime lock that owns a pool runtime (nil for the UI runtime, which its scheduler owns).
func (p *GojaPlugin) BindPluginAPIs(vm *goja.Runtime, logger *zerolog.Logger, scheduler gojautil.AsyncScheduler, vmLock sync.Locker) {
	fm := FieldMapper{}
	vm.SetFieldNameMapper(fm)

	// Bind the store
	p.store.Bind(vm, scheduler)
	// Bind mutable bindings
	gojautil.BindMutable(vm)
	// Bind await bindings
	if vmLock != nil {
		gojautil.BindAwaitLocked(vm, vmLock)
	} else {
		gojautil.BindAwait(vm)
	}
	// Bind console bindings
	_ = goja_bindings.BindConsoleWithWS(p.ext, vm, logger, p.wsEventManager)
	plugin_ui.BindDebug(vm, p.ext, p.wsEventManager)

	// Bind the app context
	p.appContext.BindApp(vm, logger, p.ext)

	// Bind permission-specific APIs
	if p.ext.Plugin != nil {
		for _, permission := range p.ext.Plugin.Permissions.Scopes {
			switch permission {
			case extension.PluginPermissionStorage: // Storage
				p.setStorage(p.appContext.BindStorage(vm, logger, p.ext, scheduler))

			case extension.PluginPermissionAnilist: // Anilist
				p.appContext.BindAnilist(vm, logger, p.ext, scheduler)

			case extension.PluginPermissionCustomClient: // Custom client
				p.appContext.BindAnilistCustomClient(vm, logger, p.ext, scheduler)

			case extension.PluginPermissionDatabase: // Database
				p.appContext.BindDatabase(vm, logger, p.ext)

			case extension.PluginPermissionSystem: // System
				if !security.IsStrict() {
					p.appContext.BindSystem(vm, logger, p.ext, scheduler)
				}
			}
		}
	}
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// bindHooks sets up hooks for the Goja runtime
func (p *GojaPlugin) bindHooks() {
	// Create a FieldMapper instance for method name mapping
	fm := FieldMapper{}

	// The hook manager of the plugin app context: the server's (S-18b (d); it was the
	// package-level global of internal/hook)
	hookManager := p.appContext.HookManager()
	// Get the type of the hook manager
	appType := reflect.TypeOf(hookManager)
	// Get the value of the hook manager
	appValue := reflect.ValueOf(hookManager)
	// Get the total number of methods in the hook manager
	// i.e. OnGetAnime, OnGetAnimeDetails, etc.
	totalMethods := appType.NumMethod()
	// Define methods to exclude from binding
	excludeHooks := []string{"OnServe", ""}

	// Create a new JavaScript object to hold the hooks ($app)
	appObj := p.loader.NewObject()

	// Iterate through all methods of the hook manager
	// i.e. OnGetAnime, OnGetAnimeDetails, etc.
	for i := 0; i < totalMethods; i++ {
		// Get the method at the current index
		method := appType.Method(i)

		// Check that the method name starts with "On" and is not excluded
		if !strings.HasPrefix(method.Name, "On") || slices.Contains(excludeHooks, method.Name) {
			continue // Skip to the next method if not a hook or excluded
		}

		// Map the method name to a JavaScript-friendly name
		// e.g. OnGetAnime -> onGetAnime
		jsName := fm.MethodName(appType, method)

		// Set the method on the app object with a callback function
		// e.g. $app.onGetAnime(callback, "tag1", "tag2")
		appObj.Set(jsName, func(callback string, tags ...string) {
			// Create a wrapper JavaScript function that calls the provided callback
			// This is necessary because the callback will be called with the provided args
			callback = `function(e) { return (` + callback + `).call(undefined, e); }`
			// Compile the callback into a Goja program
			pr := goja.MustCompile("", "{("+callback+").apply(undefined, __args)}", true)

			// Prepare the tags as reflect.Values for method invocation
			tagsAsValues := make([]reflect.Value, len(tags))
			for i, tag := range tags {
				tagsAsValues[i] = reflect.ValueOf(tag)
			}

			// Get the hook function from the hook manager and invokes it with the provided tags
			// The invokation returns a hook instance
			// i.e. OnTaggedHook(tags...) -> TaggedHook / OnHook() -> Hook
			hookInstance := appValue.MethodByName(method.Name).Call(tagsAsValues)[0]

			// Get the BindFunc method from the hook instance
			hookBindFunc := hookInstance.MethodByName("BindFunc")
			unbindHookFunc := hookInstance.MethodByName("Unbind")

			// Get the expected handler type for the hook
			// i.e. func(e *hook_resolver.Resolver) error
			handlerType := hookBindFunc.Type().In(0)

			// Create a new handler function for the hook
			// - returns a new handler of the given handlerType that wraps the function
			handler := reflect.MakeFunc(handlerType, func(args []reflect.Value) (results []reflect.Value) {
				// Prepare arguments for the handler
				handlerArgs := make([]any, len(args))

				// var err error
				// if p.interrupted {
				// 	return []reflect.Value{reflect.ValueOf(&err).Elem()}
				// }

				// Run the handler in an isolated "executor" runtime for concurrency
				// Garceslab Anime (#285): on this load's pool, not on the pool registered under
				// the plugin's ID, which is a newer load's once the plugin is reloaded.
				err := p.pool.Run(context.Background(), func(executor *goja.Runtime) error {
					// Set the field name mapper for the executor
					executor.SetFieldNameMapper(fm)
					// Convert each argument (event property) to the appropriate type
					for i, arg := range args {
						handlerArgs[i] = arg.Interface()
					}
					// Set the global variable $ctx in the executor
					// executor.Set("$$app", p.appContext)
					executor.Set("__args", handlerArgs)
					// Execute the handler program
					res, err := executor.RunProgram(pr)
					// Clear the __args variable for this executor
					executor.Set("__args", goja.Undefined())
					// executor.Set("$ctx", goja.Undefined())

					// Check for returned Go error value
					if res != nil {
						if resErr, ok := res.Export().(error); ok {
							return resErr
						}
					}

					return normalizeException(err)
				})

				// Return the error as a reflect.Value
				return []reflect.Value{reflect.ValueOf(&err).Elem()}
			})

			// Garceslab Anime (#271): checking, binding and recording the hook under hooksMu,
			// which ClearInterrupt takes to unbind them, means a hook is either unbound by the
			// unload or not bound at all (init may still be running when the UI crashes and the
			// plugin is unloaded from another goroutine).
			p.hooksMu.Lock()
			defer p.hooksMu.Unlock()

			// Bind the hook if the plugin is not interrupted
			if p.interrupted.Load() {
				return
			}

			// Register the wrapped hook handler
			callRet := hookBindFunc.Call([]reflect.Value{handler})
			// Get the ID from the return value
			id, ok := callRet[0].Interface().(string)
			if ok {
				p.unbindHookFuncs = append(p.unbindHookFuncs, func() {
					p.logger.Trace().Str("id", p.ext.ID).Msgf("plugin: Unbinding hook %s", id)
					unbindHookFunc.Call([]reflect.Value{reflect.ValueOf(id)})
				})
			}
		})
	}

	// Set the $app object in the loader for JavaScript access
	p.loader.Set("$app", appObj)
}

// normalizeException checks if the provided error is a goja.Exception
// and attempts to return its underlying Go error.
//
// note: using just goja.Exception.Unwrap() is insufficient and may falsely result in nil.
func normalizeException(err error) error {
	if err == nil {
		return nil
	}

	jsException, ok := err.(*goja.Exception)
	if !ok {
		return err // no exception
	}

	switch v := jsException.Value().Export().(type) {
	case error:
		err = v
	case map[string]any: // goja.GoError
		if vErr, ok := v["value"].(error); ok {
			err = vErr
		}
	}

	return err
}

// handlePromiseResult waits for a promise to resolve and returns the appropriate error
func (p *GojaPlugin) handlePromiseResult(promise *goja.Promise) error {
	// force stop after 30 seconds
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	_ = gojautil.WaitForPromise(ctx, promise)

	return nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////
