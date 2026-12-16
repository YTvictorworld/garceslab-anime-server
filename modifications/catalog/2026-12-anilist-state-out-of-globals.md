# The AniList client and cache state are no longer package globals

Date: 2026-12
Files: `internal/api/anilist/transport.go`, `internal/api/anilist/client.go`, `internal/api/anilist/request_provider.go`, `internal/api/anilist/custom_query.go`, `internal/api/anilist/compound_query.go`, `internal/api/anilist/media_helper.go`, `internal/api/anilist/client_mock.go`, `internal/platforms/shared_platform/health.go`, `internal/platforms/shared_platform/cachelayer.go`, `internal/platforms/shared_platform/cachelayer_queue.go`, `internal/platforms/anilist_platform/anilist_platform.go`, `internal/core/app.go`, `internal/core/anilist.go`, `internal/core/profiles.go`, `internal/core/modules.go`, `internal/handlers/anilist.go`, `internal/handlers/profiles_data.go`, `internal/plugin/anilist.go`, `internal/plugin/app_context.go`, `internal/profiles/importer/anilist_account.go`, `docs/development/testing.md`

## 2026-12 (AniList state out of package globals, refactor step S-17b, phase 1)

- **AniList requests** (`internal/api/anilist`): Seanime kept the current request provider
  (official or custom API), the rate limit blocker, the time of the last "rate limited" toast
  and the "don't log failed requests" flag in package variables, with the official API chosen
  in `init`. They are now one `anilist.Transport` (`transport.go`), created once in
  `core.NewApp` and given to every client (`NewAnilistClient(transport, token, cacheDir)`);
  `UseOfficialAPI`, `UseCustomAPI`, `SetRequestProvider`, `CurrentRequestProvider[Name]`,
  `CustomQuery` and `FetchBaseAnimeMap` are its methods. All clients still share one provider
  and one rate limit. `EdgeNarrowFormats`/`EdgeBroaderFormats` are functions instead of
  variables. Nothing changes for the user.
- **AniList cache layer** (`internal/platforms/shared_platform`): `ShouldCache`, `IsWorking`,
  the last client and the failure tracking were package variables, and `init` started the
  health check (every 10 s) and the cleanup of old failures (every 5 min). They are now one
  `shared_platform.Health` (`health.go`), created and started once in `core.NewApp` and given
  to every cache layer (`NewCacheLayer(health, ref, ...)`, `NewAnilistPlatform(health, ...)`);
  the loops still run for the life of the process, with the same threshold (4 failures in
  30 s), toasts and events. The settings and the cache layer status endpoints use the app's
  instance (`core.App.AnilistHealth`), plugins and the importer the app's transport.
- Tests build their own transport and health state; the characterization tests only changed
  in that plumbing. New tests: `health_test.go`, `transport_test.go`. See
  `../../docs/development/testing.md`.
