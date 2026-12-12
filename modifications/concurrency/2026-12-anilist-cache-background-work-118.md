# The AniList cache layer's background work can be stopped (#118)

Date: 2026-12
Files: `internal/platforms/shared_platform/cachelayer.go`, `internal/platforms/shared_platform/cachelayer_queue.go`, `internal/platforms/anilist_platform/anilist_platform.go`, `internal/platforms/simulated_platform/simulated_platform.go`, `internal/core/app.go`, `internal/core/profiles.go`, `docs/development/testing.md`

## 2026-12 (the AniList cache layer's background work can be stopped, #118)

- **AniList cache layer** (`internal/platforms/shared_platform/cachelayer.go`,
  `cachelayer_queue.go`): `NewCacheLayer` started the queued list update sync (at once, then
  every 10 seconds) on a goroutine that never stopped. Background cache writes, background
  refreshes and collection tracking also ran on goroutines nothing waited for. So every cache
  layer the server built kept syncing the same queue folder forever: three at startup (AniList,
  simulated and profiles platforms), plus one more for each login, logout or restart. Tests
  failed with "TempDir RemoveAll cleanup: directory not empty". The cache layer now has a
  `Close` that cancels this work and waits for it. After `Close`, nothing in the background
  writes to the cache folder, and calls still work, just without background work. A sync
  stopped by `Close` doesn't count as a failed attempt: the update stays queued. Test:
  `cachelayer_close_test.go`.
- **Platforms and the app** (`anilist_platform.go`, `simulated_platform.go`,
  `internal/core/app.go`, `internal/core/profiles.go`): closing the AniList or simulated platform
  (as a platform switch does) closes its cache layer. The app's cleanup, on stop and before a
  self-update restart, closes the startup platforms, the active one and the profiles runtime's
  cache layer.
- **Tests** (`cachelayer_test.go`): `newTestCacheLayer` closes the cache layer in `t.Cleanup`,
  before the temporary folder is removed. The package sets the global event manager once in
  `TestMain` instead of swapping it inside a test: the process-wide AniList health check reads
  it, and it was nil in long runs. See
  [docs/development/testing.md](../../docs/development/testing.md).
