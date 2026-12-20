# "Server ready" and the AniList account no longer race with requests (#348)

Date: 2026-12
Files: `internal/core/app.go`, `internal/core/anilist.go`, `internal/core/modules.go`, `internal/host/legacyapp/app.go`, `internal/events/websocket.go`, `internal/catalog/anilistcache/`, `internal/catalog/anilistapi/client.go`, `docs/development/testing.md`

## 2026-12 (status page and AniList refresh, #348)

- **"Server ready" is an atomic flag** (`internal/core/app.go`, `internal/core/modules.go`):
  Seanime set the plain field `App.ServerReady` from the AniList refresh's goroutine while every
  `/status` request read it (a data race the race detector reported in the mobile route
  test). It is an `atomic.Bool` read with `App.ServerReady()` now, and the refresh goroutine
  keeps its own `err` instead of sharing the caller's.
- **The AniList account is an atomic pointer** (`internal/core/anilist.go`): a login, a logout
  (which can start from any failing request) or a refresh replaced `App.user` while requests read
  it through `GetUser`, `GetUsername` and `GetUserAnilistToken`. It is stored and loaded
  atomically now. See `docs/development/testing.md`; tests in
  `internal/host/legacyapp/server_ready_race_test.go` (`-race`).
- **The global event sender is an atomic pointer** (`internal/events/websocket.go`): every
  `NewWSEventManager` replaced the package variable `GlobalWSEventManager` while the AniList
  cache's health check and rate-limit toasts of an app created earlier read it (the mobile
  server started again in the same process, tests). It is read with `GlobalWSEventManager()`
  now, and sending through it does nothing before the first manager. Test in
  `internal/events/global_manager_race_test.go` (`-race`).
