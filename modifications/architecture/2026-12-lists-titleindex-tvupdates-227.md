# The per-profile lists, the title index and the TV updates become modules (#227)

Date: 2026-12
Files: `internal/modules/library/**` (was `internal/profiles/localplatform/*`, `internal/profiles/router/*`, part of `internal/profiles/importer/*`, `internal/database/db_bridge/{playlist,legacy_playlist}.go`), `internal/modules/titleindex/**` (was `internal/titleindex/*`, `internal/core/title_index.go`, `internal/handlers/search_suggest.go`), `internal/modules/tvupdates/**` (was `internal/tvupdates/*`, `internal/handlers/tv_updates.go`), `internal/core/{app,config,modules,profiles,tv_updates}.go`, `internal/handlers/{routes,playlist,profiles_data,profiles_library}.go`, `internal/playlist/manager.go`, `internal/library/entries/playlist.go`, `internal/profiles/{service.go,importer/importer.go,settings/settings.go}`, `internal/host/{run,legacy,module,modules,module_config}.go`, `codegen/internal/type_prefixes.go`, `internal/archtest/legacy_allowlist.txt`

## 2026-12 (refactor PR 1: steps S-17d and S-09, #227)

No behaviour change. Seanime's playlist queries and the profiles feature's per-profile lists
(list entries, custom lists, favourites, activity log, the AniList list imports) moved into the
library module. Legacy code uses them only through `contracts/lists`; `core.NewApp` builds them
with constructors that `internal/host` passes. The profile export keeps its format in
`internal/profiles/importer` and asks the library for the lists. The title index and the TV
updates became the modules `titleindex` and `tvupdates`, wired by `internal/host`, which reads
their environment variables. The routes, their answers and the generated TypeScript types are the
same; the characterization tests in `internal/handlers` lock them.

The one exception is the `mobile/` build, which calls `core.NewApp` and `handlers.InitRoutes`
without `internal/host` and can't import a module: it gets no playlist store (the playlist routes
answer 503 and the playlist manager refuses a start instead of crashing), and since its routes are
mounted without modules, `GET /api/v1/search/suggest` and `/api/v1/tv-updates/*` answer 404 there.
`mobile/` is planned to be parked; see `internal/modules/library/README.md`.
