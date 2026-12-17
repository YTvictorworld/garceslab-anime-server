# The catalog module: the AniList cache, the platform and custom sources move; the host bridge goes

Date: 2026-12
Files: `internal/modules/catalog/` (`module.go`, `contracts/catalog.go`, `contracts/platform/`, `application/`, `README.md`), `internal/catalog/anilistcache/`, `internal/catalog/anilist_platform/`, `internal/catalog/customsource/`, `internal/host/module.go`, `internal/host/modules.go`, `internal/host/legacy.go`, `internal/host/moduleset_test.go`, `internal/modules/episodetags/application/ports.go`, `internal/core/app.go`, `internal/core/anilist.go`, `internal/core/profiles.go`, `internal/profiles/metadata/metadata.go`, `codegen/internal/type_prefixes.go`, `docs/architecture/overview.md`, `docs/development/testing.md`, `AGENTS.md`

## 2026-12 (the catalog module, refactor step S-17b, phase 3)

- **The `Platform` interface and its hook events** (`internal/platforms/platform` →
  `internal/modules/catalog/contracts/platform`, still `package platform`): about 20 legacy
  packages use it and it needs only module contracts, so it is a contract of the catalog.
- **The catalog module** (`internal/modules/catalog/module.go`): its first contract,
  `contracts.Catalog` (`MalID`: an anime's MyAnimeList id and AniList status), answered from the
  AniList platform in use at the time of each call, exactly as `internal/host`'s
  `legacyCatalog` did. `internal/host` builds the catalog module first and gives its `Catalog`
  to the episode tags; `legacyCatalog` is deleted and `legacy.go` passes only
  `core.App`'s `AnilistPlatformRef.Get`. The startup log has one more
  `host: Module started` line (`"module":"catalog"`).
- **The AniList cache layer and its health state** (the cache part of
  `internal/platforms/shared_platform` → `internal/catalog/anilistcache`, package
  `anilistcache`), **the AniList platform with the shared platform helpers**
  (`internal/platforms/anilist_platform` and `shared_platform/shared.go` →
  `internal/catalog/anilist_platform`) and **the custom sources** (`internal/customsource` →
  `internal/catalog/customsource`) move unchanged next to the AniList client. They stay outside
  `internal/modules` for now: `core` builds them (also from `mobile/`, which can't import a
  module) and seven legacy packages use the custom source ids and manager, and legacy code may
  import a module only through its contracts. The cache stays network first and behind the
  `anilist.AnilistClient` port, the swap point for a later cache-first cache.
- The TypeScript types keep their names; only the file paths in comments and the order of the
  plugin hook declarations changed in the generated files. Nothing changes for the user; the
  characterization tests moved with the code and only changed in package names and imports
  (the shared helpers' tests got their own copy of the in-memory AniList client).
