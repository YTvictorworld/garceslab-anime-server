# Episode tags move into the first module (#115)

Date: 2026-12
Files: `internal/modules/episodetags/`, `internal/episodetags/` (removed), `internal/core/episode_tags.go` (removed), `internal/core/app.go`, `internal/handlers/anime_episode_tags.go` (removed), `internal/handlers/routes.go`, `internal/host/module.go`, `internal/host/modules.go`, `internal/host/module_config.go`, `internal/host/legacy.go`, `internal/host/doc.go`, `codegen/internal/generate_handlers.go`, `codegen/generated/`, `seanime-web/src/api/generated/types.ts`, `seanime-web/src/api/generated/endpoint.types.ts`, `docs/architecture/overview.md`, `docs/development/codegen.md`, `docs/features/episode-tags.md`, `AGENTS.md`

## 2026-12 (refactor step S-08, #115)

Nothing changes for people using the app: `GET /api/v1/anime/episode-tags/{id}` answers the same
bytes, at the same path, behind the same server password, and is still public for profiles.

- **`internal/modules/episodetags`**, the first module (Garceslab Anime code, moved with
  `git mv`): `domain/` (episode kinds, the cached data of one anime, which AniList statuses count
  as airing), `contracts/` (`Service` and the `Response` the API returns), `application/` (the
  `Manager` that answers from the cache and fetches in the background, and the `Service` that
  turns an AniList id into a MyAnimeList id; `ports.go`), `infrastructure/jikan` (the
  Jikan-compatible providers), `infrastructure/filecache` (the files in
  `<data dir>/episode-tags`, same format) and `webapi/` (the handler). `module.go` replaces
  `internal/core/episode_tags.go` and takes a typed `Config`; `internal/host/module_config.go`
  reads `SEANIME_EPISODE_TAGS_DISABLED` and `SEANIME_EPISODE_TAGS_PROVIDERS` into it, with the
  same meaning as before. The module's `README.md` says why each folder exists. See
  `docs/architecture/overview.md` ("The first
  module: episode tags").
- **`core.App`** loses its `EpisodeTags` field; the module starts with the other modules,
  after the routes and before the HTTP server, and stops with them (when the self-updater takes
  over), as `core.App`'s cleanup did. Its log lines keep their text and gain
  `"module":"episodetags"`.
- **`internal/host`** (Garceslab Anime code): the module list has its first module; `host.Deps`
  gains the data folder, "is the server offline" and `Catalog`, which `legacy.go` answers from
  the AniList platform (what the old handler read) until the catalog module exists.
- **`internal/handlers/routes.go`** (Seanime code): the episode tags route, a Garceslab Anime
  addition, is no longer registered there; the module registers it in the same `/api/v1` group.
- **Codegen** (`codegen/internal/generate_handlers.go`, Seanime code): in a module's `webapi/`
  only functions with an `@route` comment are endpoints, and test files are skipped
  (`internal/handlers` keeps Seanime's rule). The generated TypeScript types are the same; only
  the `Filepath`/`Package` comments and the section of the three `EpisodeTags_` types change in
  `types.ts` and `endpoint.types.ts`. See `docs/development/codegen.md`.
- Tests per layer (`domain`, `application` with fakes of the ports, `jikan`, `filecache`,
  `webapi` with the exact bytes of each answer, `module_test.go` end to end), `host` tests for
  the module list and the AniList bridge, and the startup smoke test asks the module's route.
