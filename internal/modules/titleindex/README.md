# Title index module

Search as you type from a local index of anime titles (manami-project's anime-offline-database,
ODbL): `GET /api/v1/search/suggest` (see `docs/features/title-search.md`). Refactor step S-09
(#227) moved it here from `internal/titleindex`, `internal/core/title_index.go` and
`internal/handlers/search_suggest.go`; the route and its answers didn't change. The module is
flat, because it is small. Why each part exists:

- `module.go`: the wiring that `internal/host` calls: builds the manager in
  `<data dir>/title-index` from its `Deps`, starts and stops the background refresh. Host reads
  `SEANIME_TITLE_INDEX_DISABLED` (`module_config.go`); the module never reads the environment.
- `index.go`, `normalize.go`: the index and the search (parsing, normalisation, ranking).
- `manager.go`: the cached download, the weekly refresh and the in-memory index; it is the
  `contracts.Service`.
- `contracts/`: the answer (`Suggestion`, TypeScript `TitleIndex_Suggestion`, as before) and the
  `Service` the handler asks.
- `webapi/`: the handler (same file name as before, so the web's endpoint group doesn't change).
