# Codegen: the generated API types
<!-- summary: The generated API types of the web and the TV: running codegen, how type names are chosen (by import path for `internal/modules`), adding a module, regenerating the AniList client, the "Stable codegen" CI check -->

The web interface and the TV app don't write the server's API types by hand. `codegen/` reads the
Go code and writes them. If a generated type name changes, code that uses the old name stops
compiling. So this page covers how names are chosen and how CI keeps them stable.

## Running it

```sh
cd codegen && go run main.go      # or, from the repository root: go generate ./codegen/main.go
```

It needs only Go: no network once the Go modules are downloaded, and no web build. It takes a few
seconds. Run it after changing a route handler, its `@route`/`@returns` comments, or a struct that
a handler returns, then commit what it changed.

What it reads:

- route handlers (functions with `@route`, `@returns`, `@param` comments, and a local `body`
  struct for the request body) from every
  `internal/modules/<module>/webapi/` and `internal/parked/<feature>/webapi/` (and from
  `internal/handlers/` if it exists: the legacy handlers were read from there until S-19 (b)
  moved them into modules and deleted the folder); see [How handlers are read](#how-handlers-are-read);
- every exported type under `internal/`;
- `internal/modules/extensions/application/plugin/ui/events.go` and
  `internal/modules/extensions/application/extensionrepo/goja_plugin_types/` for the plugin types.

What it writes (all committed, except `hooks.mdx`, which is git-ignored):

| File | Used by |
|---|---|
| `codegen/generated/handlers.json`, `public_structs.json`, `hooks.json` (and `hooks.mdx`) | codegen's own later steps |
| `seanime-web/src/api/generated/types.ts`, `endpoints.ts`, `endpoint.types.ts`, `hooks_template.ts` | the web interface; the TV app keeps a copy of `types.ts` and `endpoints.ts` in its `src/api/generated/` |
| `seanime-web/src/app/(main)/_features/plugin/generated/plugin-events.ts` | the web's plugin UI |
| `internal/modules/extensions/application/extensionrepo/goja_plugin_types/app.d.ts` (was `internal/extension_repo/…` until S-18b) | plugin authors (types of plugin hooks) |
| `internal/events/endpoints.go` | the server (endpoint keys for WebSocket events) |

## How handlers are read

In every `internal/modules/<module>/webapi/` and in every
`internal/parked/<feature>/webapi/`, **only functions with an `@route` comment** are endpoints,
and `_test.go` files are skipped. Constructors, helpers and tests can have doc comments like any
Go code. (Modules got this rule in S-08, `internal/handlers` in #117, parked features in S-16;
before that, every function with a doc comment in `internal/handlers` was read as a handler,
tests included, and ended up in `handlers.json` and as empty sections in `endpoint.types.ts`.)

## How types are named

Every exported Go type becomes `<prefix><TypeName>` in TypeScript, e.g. `anilist.BaseAnime` →
`AL_BaseAnime`. The prefix depends on where the package is
(`codegen/internal/type_prefixes.go`):

- **Packages in `internal/modules/<module>/…`** (the new layout of the refactor, #51) take the
  prefix from the `moduleTypePrefixes` table, by **import path**. There is one row per module,
  and every package of the module (`domain`, `contracts`, `webapi`, …, and `module.go` in the
  module root) shares the module's prefix:

  | Import path (and everything below it) | TypeScript prefix |
  |---|---|
  | `seanime/internal/modules/episodetags` | `EpisodeTags_` |
  | `seanime/internal/modules/titleindex` | `TitleIndex_` |
  | `seanime/internal/modules/tvupdates` | `TVUpdates_` |
  | `seanime/internal/modules/catalog` | `Catalog_` |
  | `seanime/internal/modules/catalog/contracts/anilist` | `AL_` (as `internal/api/anilist` had) |
  | `seanime/internal/modules/catalog/contracts/metadata` | `Metadata_` (as `internal/api/metadata` had) |
  | `seanime/internal/modules/debrid` | `Debrid_` (as `internal/debrid/debrid` had) |
  | `seanime/internal/modules/debrid/infrastructure` | `""` (the provider adapters had no prefix) |

  (The table in the code has more rows, e.g. the extension contracts and the parked features.)

  The package *name* can't be used there, because `domain` or `webapi` exist in every module.
- **Packages in `internal/parked/<feature>/…`** (parked features, switched-off skeletons, see
  [Parking a feature](../architecture/overview.md#parking-a-feature)) follow the same rule, with
  rows in the same table: `{ImportPath: parkedImportPath + "/<feature>", TSPrefix: "<Old>_"}`.
  The prefix is the one the feature's package had before it was parked (from
  `typePrefixesByPackage`), so the types its `contracts/` keeps have the same TypeScript names
  and the web and the TV app still compile.
- **Every other package** keeps the old rule: the prefix comes from its package name in
  `typePrefixesByPackage` (`codegen/internal/generate_structs.go`), and is `""` when the name isn't
  listed. That table is frozen; it only shrinks as packages move into `internal/modules`.

In codegen's JSON files, a package is named by its package name outside `internal/modules` and
`internal/parked` (as before), and by its path below `internal/` inside them, e.g.
`modules/episodetags/domain` or `parked/report/contracts`. That key
is unique per package, so two modules' `domain.Job` types never get mixed up.

### Adding a module

1. Before creating `internal/modules/<module>/`, add a row to `moduleTypePrefixes`:
   `{ImportPath: modulesImportPath + "/<module>", TSPrefix: "<Module>_"}`.
   - If the module takes over a package that already has a prefix, use **that same prefix**
     (e.g. episode tags keep `EpisodeTags_`), so the web and the TV see the same names.
   - Module rows can't share a prefix (`TestModuleTypePrefixesAreUnique`).
   - A longer row can give one sub-package its own prefix, for a package that keeps its old names.
     Example: `{ImportPath: modulesImportPath + "/playback/infrastructure/directstream", TSPrefix: "Directstream_"}`.
     Use `""` for a package that had no prefix (e.g. today's `profiles`).
   - A row with `Exact: true` matches only its own package, not the ones below it. The
     extensions module uses it for its root and its `webapi` (S-18b): its `contracts` keep
     `Extension_` and the repository `ExtensionRepo_`, and any new package of the module needs a
     row of its own instead of silently taking one of those prefixes. The plugin API (S-18b (b):
     `application/plugin`, `plugin/prompt`, `plugin/ui`) and the storage table
     (`infrastructure/sqlite`) have exact rows too; `plugin/ui` keeps `PluginUI_` (its package is
     still `plugin_ui`, imported with that name written out), and `plugin` and `plugin/prompt`
     take `Plugin_` and `PluginPrompt_` (#298: their types are internal and don't reach the
     TypeScript output, so the prefix only keeps a same-named type elsewhere from clashing). So do
     the JavaScript runtime (S-18b (c): `application/gojaruntime`, `application/gojabindings`,
     packages `goja_runtime` and `goja_bindings`, no prefix as before) and the extension bank
     (`application/bank`).
   - If a moved package keeps a package name that isn't its folder name (the extension
     contracts keep `package extension` in `contracts/`, `package hibiketorrent` in
     `hibike/torrent/`), every file must import it **with that name written out**
     (`extension "seanime/internal/modules/extensions/contracts"`): codegen reads the name from
     the import line, or else assumes the folder name, and wouldn't find the types.
2. Put route handlers in `internal/modules/<module>/webapi/`. Keep the **file name** when you
   move a handler file (`git mv`): the web groups endpoints by file name
   (`API_ENDPOINTS.<FILE NAME>`). Keep the handler's name and its `@summary`, `@desc`, `@param`
   and `@route` lines as they are.
3. In `@returns`, write the type with its package as imported in that file
   (`@returns contracts.Status`, or the alias you used).
4. Run codegen. The committed generated files must not change, unless you meant to change the API.
   When code moves, `public_structs.json` and `handlers.json` change, and in `types.ts` and
   `endpoint.types.ts` the `Filepath`/`Package` comments and the section a type sits in change
   (types are grouped by package). The type declarations themselves must stay the same: that is
   what the web and the TV compile against. Episode tags (S-08) is an example: the same 449
   declarations in `types.ts`, `endpoints.ts` and `hooks_template.ts` byte-identical.

A route that answers with a type of another module's `webapi` (the login and the settings saves
answer with the system module's `Status`) can't import it (archtest); its `@returns` names it as
`system.Status`: codegen gives an unknown package name the prefix `""`, so the TypeScript name is
`Status`, the same as the system module's own routes (S-19 (b)).

A handler in a module may name a type of its own package with the package name in `@returns`
(`@returns webapi.ProfileSettingsResponse`), unless an import of the file already uses that name.

Codegen stops with an error instead of producing wrong names:

- a package in `internal/modules/<module>` or `internal/parked/<feature>` (or an import of one)
  without a row:
  `no TypeScript type prefix for package … add a row for … to moduleTypePrefixes`;
- two files with routes and the same name in different folders (except a parked feature's
  `webapi/`, which may reuse the name of a legacy file on purpose: its routes stay in that web
  group, e.g. the extension playground's `extensions.go` in `API_ENDPOINTS.EXTENSIONS`; the
  endpoint then moves to the end of the group in `endpoints.ts`, with the same name and type;
  and `profiles_data.go`, split on purpose in S-12 between the profiles and the library
  modules' `webapi/`, so `API_ENDPOINTS.PROFILES_DATA` keeps every endpoint; the order inside
  the group changes, not the names; and `debrid.go`, split in S-15 (d) between the debrid
  settings and the torrents on the account (`internal/handlers` until S-19 (b), the debrid
  module's `webapi/` since) and the playback module's `webapi/` (the stream start and cancel),
  so `API_ENDPOINTS.DEBRID` keeps every endpoint);
- two Go types that would get the same TypeScript name in `types.ts`.

## The AniList client

The AniList types (`AL_…`) aren't written by hand either: `gqlgenc` generates them, with the
client, from the queries in `internal/modules/catalog/contracts/anilist/queries/*.graphql`
(`client_gen.go`, `models_gen.go`). Regenerate them with

```sh
scripts/anilist-gqlgen.sh                # runs gqlgenc (needs the network), then strips
scripts/anilist-gqlgen.sh --strip-only   # only strips the files as they are
```

The script deletes what gqlgenc writes and this code base doesn't keep: the
`var All<Enum> = []<Enum>{…}` list of every enum and the `DocumentOperationNames` map. Nothing in
the server, the web or the TV app used them, and the package is a module's `contracts`, which has
no package-level variables ([archtest](../architecture/archtest.md)). It fails if the generated
files still have a package-level variable. `TestCharGeneratedEnums` checks every enum against
its own copy of the values (`generated_enum_values_test.go`): add a new enum's values there.
Then run codegen as above: the TypeScript types must not change unless the schema did.

## Stable codegen in CI

The **Go** job of CI runs `scripts/codegen-check.sh` (step "Stable codegen"). It runs codegen
and fails if any file changed, i.e. if the committed generated files aren't exactly what the Go
code produces. To fix it, run codegen and commit the result. You can run the same check locally:

```sh
scripts/codegen-check.sh
```

When it fails, it leaves the regenerated files in your tree. It also fails if you edited a
generated file by hand: codegen overwrites the edit.
