# Extensions module

Extensions (torrent, manga and online streaming providers, custom sources) and plugins are
JavaScript code run by the server. This module holds what the rest of the server needs to talk to
them (the contracts, refactor step S-18a) and, since S-18b, the code that installs, loads and lists
them, with its routes. S-18b goes in several PRs; the first one (#269) moved the extension
repository and the routes, the second (#295) the plugin API (`internal/plugin`, with its UI and
prompt manager) without its global `plugin.GlobalAppContext`, the third (#299) the JavaScript
runtime and its bindings (`internal/goja`, without their package variables) and made the
extension bank an interface whose change notices go through the event bus, and the fourth (#306)
made the hook manager an instance the module creates, which core passes to everything that
triggers a plugin hook, instead of the global `hook.GlobalHookManager`. The fifth (#324) moved
the last two legacy packages in: the hook manager's types (`internal/hook`, now
`contracts/hook`, without its package-level fallback manager) and the runtime helpers the plugin
API and the bindings share (`internal/util/goja`, now `application/gojautil`, without its
package-level per-runtime lock registry).

- `module.go` (only `internal/host` imports it): `New(Deps)` builds the hook manager, the extension
  bank (on the server's event bus) and the extension repository; `core.NewApp` calls host's
  `newExtensions` (`core.ConfigOptions.NewExtensions`, also on mobile) with the extension folder,
  the websocket events, the file cache and the event bus, and keeps `HookManager()` (the server's
  hook manager, `core.ExtensionsParts.HookManager`: core passes it to every legacy piece and module
  that triggers a hook, see "The hook manager" below), `ExtensionBankRef()` (the
  bank, which core shares with the catalog's platforms, the metadata provider and the torrent
  repository), `Repository()` (the contract) and `SetPluginModules`, through which
  core gives the plugin API the app's modules (`core.PluginModules`, which host passes on field
  by field as `PluginModules`, the plugin app context's `AppContextModules`). Host sets the
  routes' ports (`SetPorts`: the legacy privileged-access check, the request's client id, the
  `ManageExtensions` feature) and mounts `Routes` once `core.App` exists. `Start` and `Stop` do
  nothing: core loads the extensions at startup (custom sources first, then the others in the
  background) and its cleanup stops the repository's update check, as before.
- `application/extensionrepo` (package `extension_repo`, was `internal/extension_repo`): the
  extension repository: installing, updating, enabling and disabling extensions, loading them
  into JavaScript VMs (the goja providers and plugins), their user config, the plugin settings and
  permissions, the marketplace, the background update check. `goja_plugin_types/` has the
  TypeScript definitions plugin authors use (codegen writes `app.d.ts`). Import it as
  `extension_repo "seanime/internal/modules/extensions/application/extensionrepo"` (codegen reads
  the name from the import line); its TypeScript names keep `ExtensionRepo_`. It builds the
  plugin app context (`PluginContext()`, with its logger, prompt manager and storage table) and
  passes it to every plugin and provider it loads.
- `application/bank` (S-18b (c)): the extension bank (`extension.UnifiedBank`): the loaded
  extensions, and their change notices on the event bus, three topics
  (`extensions.extension-added`, `extensions.extension-removed`,
  `extensions.custom-sources-changed`) with keep-latest subscriptions: a notice only says
  "something changed", the subscriber reads the bank again, so a newer notice replacing an unread
  one loses nothing. A subscriber asks only for the notices it reads
  (`Subscribe(name, extension.NoticeCustomSourcesChanged)`), and its channels close with the bus
  on shutdown. `core.NewApp` creates the server's bus because the bank is built there; host gives
  the modules the same bus (`core.App.EventBus`) and closes it after stopping them. Tests and
  tools without the server's bus use `bank.NewStandalone()`.
- `application/gojaruntime` (package `goja_runtime`, was `internal/goja/goja_runtime`, S-18b (c)):
  the pools of JavaScript VMs: one private pool per load of an extension or plugin
  (`NewPrivatePool`, `Pool.Run` under the VM's lock, `DeletePool` only of the load's own
  pool, #285), and the shared pool. The manager owns the lock of each of its runtimes
  (`Manager.RuntimeLock(vm)`, a `gojautil.RuntimeLocks`; a package-level registry until S-18b (e))
  and gives it to the bindings that settle results from other goroutines.
  `application/gojabindings` (package `goja_bindings`, was `internal/goja/goja_bindings`): what
  extensions get besides the plugin API: `fetch` (its promises settled on the VM's own scheduler
  or under the VM's lock, which `BindFetch` is given, #283), ChromeDP (also in a scheduler
  variant for the plugin UI; `BindChromeDP` is given the lock too), crypto, the HTML document parser, `FormData`,
  `AbortController`, the console, `$scannerUtils` and the torrent helpers. Import them with their
  package names written out. No package variables: the fetch client is built per request (each
  request used a clone with its own transport and cookie jar anyway), the always-allowed domains
  and the JavaScript name exception are functions, the search syntax patterns plain loops. Every
  redirect a fetch follows is checked like its first URL, and where it connects
  (`fetch_redirect_guard.go`); both fetch clients check TLS certificates (#302, see
  `docs/features/extension-network-access.md`).
- `application/gojautil` (package `gojautil`, was `internal/util/goja`, S-18b (e)): what the
  runtime, the bindings, the repository and the plugin API share to run code on a VM safely: the
  `Scheduler` that owns a VM (the plugin UI's, with the timer queue of #307 on top in
  `plugin/ui`), the `RuntimeQueue` of a VM owned through its lock, `RuntimeLocks` (the lock of
  each VM; the runtime manager owns one), `$await` and the promise helpers, the mutable bindings.
  No package variables.
- `application/plugin` (package `plugin`, was `internal/plugin`, S-18b (b)): the plugin API, what
  plugins call in JavaScript (`$storage`, `$anilist`, `$database`, `$system`, `ctx.anime`,
  `ctx.playback`…), bound from the plugin app context (`AppContext`, `NewAppContext`), which holds
  the app's modules core gives it and the plugins' shared `$storage` state. Secret settings never
  reach plugins and secret writes always ask (`app_settings.go`, `app_settings_keys.go`).
  `plugin/ui` (package `plugin_ui`; import it with that name written out, TypeScript names
  `PluginUI_`) is the plugin UI (trays, webviews, the DOM, actions, the events of
  `plugin-events.ts`); `plugin/prompt` asks the user before a plugin acts. No package variables:
  the component props, webview slots, cron macros and the DOM sanitizer's names are functions.
- `infrastructure/sqlite`: the module's table, `plugin_data` (the plugins' `$storage` data):
  `PluginDataStore` implements the plugin API's port of the same name.
- `webapi/extensions.go`: the `/api/v1/extensions/...` routes (was `internal/handlers/extensions.go`;
  same file name, so the web's endpoint group `EXTENSIONS` doesn't change). The pending plugin
  permission challenges are the handler's. The custom source routes (`/api/v1/custom-source/...`)
  are still legacy handlers, using the `Repository` contract.
- `contracts/repository.go`: `Repository`, what core (loading the extensions, the plugins'
  extension actions) and the custom source routes use of the repository.
- `contracts/`: the extension types (`Extension`, `Type`, `Language`, user config), the plugin
  manifest and its permissions, the wrappers that pair an extension with its provider, and the
  extension bank's interface (`UnifiedBank`, implemented by `application/bank`), which holds the
  loaded extensions and tells subscribers when one is added or removed (`BankSubscriber`, the
  notices `ExtensionAdded`, `ExtensionRemoved`, `CustomSourcesChanged`), with
  `GetExtension`/`RangeExtensions` for typed lookups.
- `contracts/hibike/{torrent,manga,onlinestream}`: the provider interfaces and the data that
  extensions return (Seanime's "hibike" types). Extensions are written against them, so their
  JSON shapes are a public contract.
- `contracts/hook_resolver`: the base of every hook event (`Event`, `Resolver`) that plugins
  listen to.
- `contracts/hook` (package `hook`, was `internal/hook`, S-18b (e)): the hook manager
  (`hook.Manager`, one hook per event plugins can listen to), the hook type (`Bind`, `Unbind`,
  `Trigger`), `TriggerHook`, and `hook/hooktest`, the recorder of the hook characterization
  tests. It is in the contracts because other modules and legacy code trigger hooks. Its types
  have no TypeScript prefix, as before (codegen row).
- `contracts/` also has the custom source contract (`CustomSourceExtension`), and
  `contracts/hibike/{customsource,tracker}` the custom source and tracker provider types. They use
  AniList's types, so they could only move here (S-17b) once those had a contracts package
  (`internal/modules/catalog/contracts/anilist`, `…/metadata`). Import them with their package
  names: `hibikecustomsource "seanime/internal/modules/extensions/contracts/hibike/customsource"`,
  `hibiketracker "…/hibike/tracker"`.

## The hook manager (S-18b (d))

Plugins react to what the server does through hooks (`$app.onGetAnime(...)`…). The hook manager
(type `hook.Manager`, in `contracts/hook` since S-18b (e)) is created once, by `New`, and
passed on:

- to the extension repository, which sets it on the plugin app context
  (`plugin.AppContext.HookManager`/`SetHookManager`): every plugin binds its hooks to it
  (`bindHooks`, the same reflection over the manager's `On…` methods as before), and the plugin
  API's own calls (`ctx.anime.getAnimeEntry`, the entries and collections it builds, the episode
  tab) trigger their hooks on it;
- through core (`core.ExtensionsParts.HookManager`, then `core.App.HookManager`) to the legacy
  pieces and the other modules: the AniList platform (`NewAnilistPlatformWithHooks`) and its
  helper, the metadata provider, AniZip and Animap, the filler manager, the schedule, the missed
  sequels list, the anime and manga entries (options field `HookManager`, given by the handlers,
  the plugin API and the direct stream manager), the torrent search and torrent stream
  repositories, the playback module (`playback.Deps.HookManager`: the debrid client and the
  direct streams), the releases module (`releases.Deps.HookManager`: the matcher and hydrator of
  the file analysis), the watch history (`NewContinuity`) and the per-profile lists
  (`NewProfileLists`, `core.NewProfilesRuntime`).

The hooks themselves, their order, their events and the lifecycle fixes (#283, #290: unbinding
under the hook's write lock, `Trigger` copying the handlers under its read lock, one VM pool per
load) didn't change. There is no package-level manager at all since S-18b (e): code built without
a manager (tests only; `TestServerCodeAlwaysPassesTheHookManager` reads the server's source)
triggers its hooks on none (`hook.OrNone`: nothing runs, the code goes on), a plugin app context
the repository didn't build gets its own on first use, and the plugin test helper
`InitTestPlugin` gives the plugin and the AniList platform it builds the test's own manager.

**Package names didn't change** when the code moved (`extension`, `hibiketorrent`,
`hook_resolver`…), so code that uses them only changed its import path. Import `contracts` with
the name it always had: `extension "seanime/internal/modules/extensions/contracts"`. Codegen
needs that name to find the types (`docs/development/codegen.md`); the TypeScript names keep
their old prefixes (`Extension_`, `HibikeTorrent_`…, rows in `codegen/internal/type_prefixes.go`).

## Routes moved from the legacy handlers

- `webapi/events_webview.go` (S-19 (b), #344): the events the clients send over the event websocket, passed to the websocket event manager's listeners (the plugins' UI, the web views); the module gives it to the system module's websocket (`ClientEvents`).

## Tables in seanime.db

The extensions module owns `plugin_data` in seanime.db (`infrastructure/sqlite`, since S-18b).
Since refactor step S-19 (c) `database.go` registers the table (owner `extensions`, version 1)
through host; the model stays in `internal/database/models` (the plugin API uses it).
