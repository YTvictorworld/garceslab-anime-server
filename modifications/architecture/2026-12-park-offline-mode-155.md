# Offline mode is parked (#155)

Date: 2026-12
Files: `internal/parked/offline/`, `internal/local/` (removed), `internal/platforms/offline_platform/` (removed), `internal/platforms/simulated_platform/` (removed), `internal/handlers/local.go` (moved), `internal/handlers/routes.go`, `internal/core/app.go`, `internal/core/anilist.go`, `internal/core/config.go`, `internal/core/modules.go`, `internal/core/offline.go` (removed), `internal/core/profiles.go`, `internal/cron/`, `internal/host/`, `internal/archtest/`, `codegen/`, `seanime-web/src/app/(main)/_features/media/_containers/media-sync-track-button.tsx`, `seanime-web/src/app/(main)/_features/navigation/main-sidebar.tsx`, `seanime-web/src/app/(main)/settings/_containers/`

## 2026-12 (refactor step S-16a, #155)

Offline mode (keeping chosen anime and manga on the server to browse them without internet) and
Seanime's "no account" simulated platform are switched off. Garceslab Anime always runs online
with local profiles.

- **Removed** (Seanime code, kept under the git tag `before-parking`): `internal/local`, the offline
  and simulated platforms, `core.SetOfflineMode`, the offline settings store, the "sync local
  data" cron job and the "sync AniList to the local account" step of the AniList refresh.
- **`offline = true`** in the config is ignored, with a warning in the log; the profiles platform is
  always used (owner's decision). Where a logged-out AniList platform used to become the simulated
  platform (paths that profiles never reach), the AniList platform stays.
- **Kept:** `<data dir>/offline/local.db` and its six tables, in
  `internal/parked/offline/models` (same schema, checked by a test against a database made by the
  old code); the profile importer still offers the "no account" anime collection
  ("server-local-account" source, owner's decision): `internal/host` passes core a reader built on
  those models.
- **`internal/parked/offline`** (the skeleton, see its `README.md`): `contracts/` keeps the
  `Local_*` types with the same names and JSON and an `OfflineMode` interface; `module.go` is the
  switched-off implementation (`ErrParked`) that `internal/host` lists; `webapi/local.go` keeps the
  twelve `/api/v1/local/*` routes, which answer `501` with code `feature_parked`.
- **Web** (Seanime code): the anime and manga pages no longer ask the server whether a media is
  kept offline; their "Save locally" button, the Offline sidebar entry and the "Upload to AniList"
  buttons show "Coming soon"; the offline settings card says offline mode is coming soon (its
  settings still save).
- **Architecture test:** the three `gorm internal/local …` exceptions are gone (the list shrinks);
  `table_owners.txt` points at the new models. The generated TypeScript types don't change.
