# Extension playground (parked)

**Parked** in refactor step S-16a (#51): switched off, with only this skeleton left. Garceslab
Anime's extensions (for example the AIOStreams provider) are written and tested outside the app,
so the in-app editor wasn't used.

## What it did

- A page of the web (Extensions → ⋮ → Playground) with a code editor where an extension developer
  wrote a manga provider, an online streaming provider or an anime torrent provider (JavaScript or
  TypeScript), picked a function (search, find chapters, find episodes, get the torrent list, …),
  gave it inputs (an AniList id, a query, an episode number) and ran it.
- `POST /api/v1/extensions/playground/run` loaded the code in a throwaway goja runtime, fetched the
  anime or manga from AniList and its metadata, called the function and answered with the value it
  returned and everything it logged. Only admins could run it (privileged extension management).

## What is left

- `contracts/`: the `Playground` interface a new implementation must offer and the request and
  answer of the route (`RunPlaygroundCodeParams`, `RunPlaygroundCodeResponse`), with the same names
  and JSON, so the generated types don't change (they never had a prefix).
- `module.go`: the switched-off implementation (`Playground()` returns `ErrParked`) and the module
  `internal/host` lists, which mounts the route.
- `webapi/extensions.go`: the same route; it answers `501` with
  `{"error": "Extension playground: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
  The file keeps the name `extensions.go` so the route stays in the web's `API_ENDPOINTS.EXTENSIONS`
  group (codegen lets a parked `webapi/` join a legacy group).
- The web shows the Playground menu entry and the Run button disabled ("Coming soon").
- No tables, no settings.

## TODO to bring it back

Future work: [#135](https://github.com/YTvictorworld/garceslab-anime-server/issues/135) (all parked features: [#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. Decide whether it is worth it: an in-app editor versus testing extensions with a small CLI or
   the test suite of the extension repository.
2. Make it part of the extensions module (S-18, `internal/modules/extensions`):
   `contracts.Playground` here becomes part of its contract; running code goes through the same
   goja runtime manager as installed extensions, with a time and memory limit.
3. Ask the catalog module (AniList anime and manga, metadata) through its contracts instead of the
   AniList platform of `core.App`.
4. Keep it admin-only, and keep extension logs out of the server log.
5. Make the route answer again, enable the web's menu entry and Run button, and remove the
   playground from the parked list in `docs/architecture/overview.md`.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`):

- `internal/extension_playground/playground.go` (`PlaygroundRepository`: `RunPlaygroundCode`, one
  runner per extension type, the debug logger; the two request and answer types are now in
  `contracts/`) and `playground_test.go`.
- `internal/handlers/extensions.go` (`HandleRunExtensionPlaygroundCode`, now in `webapi/`) and its
  route in `internal/handlers/routes.go`.
- `internal/core/app.go` (`ExtensionPlaygroundRepository`).
- The web: `seanime-web/src/app/(main)/extensions/playground/` and the menu entry in
  `seanime-web/src/app/(main)/extensions/_containers/extension-list.tsx`.
