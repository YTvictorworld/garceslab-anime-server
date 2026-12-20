# Startup routes pinned; the background jobs and the mobile server stop using core.App directly (#320)

Date: 2026-12
Files: `internal/cron/cron.go`, `internal/cron/refresh_anilist.go`, `internal/host/cron_jobs.go`, `internal/host/run.go`, `internal/host/mobile.go`, `mobile/mobile.go`, `internal/handlers/anime_entries.go`, `internal/database/db_bridge/autoselect_profile.go`, `internal/database/db_bridge/errors.go`, `internal/archtest/legacy_allowlist.txt`, `docs/architecture/archtest.md`, `docs/architecture/overview.md`, `docs/development/testing.md`

## 2026-12 (refactor step S-19 (a), #320)

Nothing changes for people using the app.

- **Startup characterization tests:** golden files with every route (method and path) the normal
  server (`internal/host/testdata/startup_routes.golden`) and the mobile server
  (`mobile/testdata/mobile_routes.golden`) mount, written before anything else moved.
- **Background jobs** (Seanime code, `internal/cron`): `RunJobs` takes a small `cron.App`
  interface instead of `*core.App`; `internal/host` passes an adapter over `core.App`
  (`cronApp`). The jobs, their intervals and their conditions are the same; the intervals are
  injectable and the jobs stop with a context, for the tests (`cron_test.go`).
- **Mobile server** (Seanime code, `mobile/`): builds, mounts and runs its server through
  `internal/host` (`NewMobileApp` with the same flags, `NewMobileEchoApp`, `InitMobileRoutes`,
  `RunMobileEchoServer`) and no longer imports `internal/core`. Same routes (golden file).
- **The legacy handlers no longer use GORM; `db_bridge` no longer imports it** (Seanime code):
  the silence status and the server's auto-select profile ask `db.IsRecordNotFound` instead of
  comparing with `gorm.ErrRecordNotFound`; characterization tests of both "row not found" paths
  first. The handlers don't use GORM at all any more. `db_bridge` doesn't import `gorm` (the only
  thing archtest checks), but its queries still go through `db.Gorm()` (11 calls in
  `autoselect_profile.go`, `torrentstream_history.go` and `localfiles.go`), unchanged; moving them
  into their owners' repositories is left for a later S-19 step.
- **`internal/archtest`:** the exceptions list goes from 12 to 8 entries (`core internal/cron`,
  `core mobile`, `gorm internal/database/db_bridge`, `gorm internal/handlers` removed).
