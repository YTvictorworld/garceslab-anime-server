# Extensions module (contracts only, for now)

Extensions (torrent, manga and online streaming providers, custom sources) and plugins are
JavaScript code run by the server. This folder holds what the rest of the server needs to talk to
them, so it depends on a contract and not on the code that runs them (refactor step S-18a). The
runtime itself (`internal/extension_repo`, `internal/plugin`, `internal/goja`) hasn't moved: that
is step S-18b, and it will add `module.go` and the other layers here.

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
