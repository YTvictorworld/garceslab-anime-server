# Extensions module

Extensions (torrent, manga and online streaming providers, custom sources) and plugins are
JavaScript code run by the server. This module holds what the rest of the server needs to talk to
them (the contracts, refactor step S-18a) and, since S-18b, the code that installs, loads and lists
them, with its routes. S-18b goes in several PRs; the first one (#269) moved the extension
repository and the routes. Still legacy packages the repository uses, to move in the next PRs:
the plugin API (`internal/plugin`, with `internal/plugin/ui` and the prompt manager
`internal/plugin/prompt`; its global `plugin.GlobalAppContext`), the JavaScript runtime and its
bindings (`internal/goja`), and the hook manager (`internal/hook`, the global
`hook.GlobalHookManager`). Making the extension bank an interface on the event bus is also left.

- `module.go` (only `internal/host` imports it): `New(Deps)` builds the extension repository;
  `core.NewApp` calls host's `newExtensions` (`core.ConfigOptions.NewExtensions`, also on mobile)
  with the extension folder, the websocket events, the file cache, the hook manager and the
  extension bank, and keeps `Repository()` (the contract) and `PromptManager()`. Host sets the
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
  the name from the import line); its TypeScript names keep `ExtensionRepo_`.
- `webapi/extensions.go`: the `/api/v1/extensions/...` routes (was `internal/handlers/extensions.go`;
  same file name, so the web's endpoint group `EXTENSIONS` doesn't change). The pending plugin
  permission challenges are the handler's. The custom source routes (`/api/v1/custom-source/...`)
  are still legacy handlers, using the `Repository` contract.
- `contracts/repository.go`: `Repository`, what core (loading the extensions, the plugins'
  extension actions) and the custom source routes use of the repository.
- `contracts/`: the extension types (`Extension`, `Type`, `Language`, user config), the plugin
  manifest and its permissions, the wrappers that pair an extension with its provider, and the
  extension bank (`UnifiedBank`), which holds the loaded extensions and tells subscribers when
  one is added or removed.
- `contracts/hibike/{torrent,manga,onlinestream}`: the provider interfaces and the data that
  extensions return (Seanime's "hibike" types). Extensions are written against them, so their
  JSON shapes are a public contract.
- `contracts/hook_resolver`: the base of every hook event (`Event`, `Resolver`) that plugins
  listen to.
- `contracts/` also has the custom source contract (`CustomSourceExtension`), and
  `contracts/hibike/{customsource,tracker}` the custom source and tracker provider types. They use
  AniList's types, so they could only move here (S-17b) once those had a contracts package
  (`internal/modules/catalog/contracts/anilist`, `…/metadata`). Import them with their package
  names: `hibikecustomsource "seanime/internal/modules/extensions/contracts/hibike/customsource"`,
  `hibiketracker "…/hibike/tracker"`.

**Package names didn't change** when the code moved (`extension`, `hibiketorrent`,
`hook_resolver`…), so code that uses them only changed its import path. Import `contracts` with
the name it always had: `extension "seanime/internal/modules/extensions/contracts"`. Codegen
needs that name to find the types (`docs/development/codegen.md`); the TypeScript names keep
their old prefixes (`Extension_`, `HibikeTorrent_`…, rows in `codegen/internal/type_prefixes.go`).
