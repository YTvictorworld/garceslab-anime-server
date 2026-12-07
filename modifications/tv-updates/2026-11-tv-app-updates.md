# Proxy to an optional TV app updater

Date: 2026-11
Files: `internal/tvupdates`, `internal/core/tv_updates.go`, `internal/handlers/tv_updates.go`, `internal/core/app.go`, `internal/handlers/routes.go`, `seanime-web/src/app/(main)/settings/page.tsx`, `codegen/`, `codegen/internal/generate_structs.go`, `docs/features/tv-updates.md`

## 2026-11 (TV app updates)

- **Proxy to an optional TV app updater** (new `internal/tvupdates`, `internal/core/tv_updates.go`,
  `internal/handlers/tv_updates.go`; `TVUpdates` field and its initialisation in
  `internal/core/app.go`, routes in `internal/handlers/routes.go`): `GET /api/v1/tv-updates/status`,
  `POST /api/v1/tv-updates/install` and `/later`, and `GET`/`PATCH /api/v1/tv-updates/settings`
  forward to a self-hosted updater with a shared token that never leaves the server
  (`SEANIME_TV_UPDATER_URL`, `SEANIME_TV_UPDATER_TOKEN`, `SEANIME_TV_UPDATER_TOKEN_FILE`, or the
  web settings). The install is refused while a TV viewer session or a relayed playback runs.
- **Web:** a "TV updates" tab in Settings (`seanime-web/src/app/(main)/settings/page.tsx`, new
  `_containers/tv-updates-settings.tsx`, `src/api/hooks/tv_updates.hooks.ts`,
  `src/lib/tv-updates/`); generated API types updated (`codegen/`, with the `tvupdates` package
  prefix in `codegen/internal/generate_structs.go`). See `docs/features/tv-updates.md`.
