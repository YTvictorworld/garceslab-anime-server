# "Check for updates" no longer fails before the settings are saved (#348)

Date: 2026-12
Files: `internal/modules/system/webapi/releases.go`, `internal/host/testdata/route_responses.golden`, `mobile/testdata/mobile_route_responses.golden`, `docs/development/testing.md`

## 2026-12 (check for updates without settings, #348)

- **"Check for updates" reads the settings safely** (`internal/modules/system/webapi/releases.go`):
  Seanime read `Settings().Library` unchecked, but the settings are nil until they are first
  saved (a new server, and the mobile server), so `POST /api/v1/check-for-updates` panicked and
  the recover middleware answered a 500 with Echo's generic message. It reads them with the
  nil-safe getter now (no settings: the update check is on, its default) and answers what it
  answers with settings: 200 with no update (updates are switched off in this build). Without
  an updater it answers the empty update its documentation promises on errors. The route
  goldens change only on that row. See `docs/development/testing.md`; tests in
  `internal/modules/system/webapi/check_for_updates_test.go`.
