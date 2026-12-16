# Replacing the AniList client stops the old AniList cache (#191)

Date: 2026-12
Files: `internal/catalog/anilist_platform/anilist_platform.go`, `internal/catalog/anilist_platform/anilist_platform_characterization_test.go`, `docs/development/testing.md`

## 2026-12 (SetAnilistClient closes the replaced cache layer, #191)

- **AniList platform** (`AnilistPlatform.SetAnilistClient` in
  `internal/catalog/anilist_platform/anilist_platform.go`): swapping the platform's client did
  not close the AniList cache layer it replaced, and `Close` then closed only the new one, so the
  old layer kept syncing queued list changes and refreshing which media are in the list until the
  server stopped (a leftover of #148). The replaced client is now closed when it is a cache layer
  and not the client being set again. Calls made on it afterwards still answer, without
  background work. Nothing in the server calls `SetAnilistClient` today, so nothing changes in use.
- **Test:** `TestSetAnilistClientClosesTheReplacedCacheLayer` replaces
  `TestCharSetAnilistClientDoesNotCloseTheCacheLayer`. See `../../docs/development/testing.md`.
