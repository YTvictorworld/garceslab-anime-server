# The metadata provider and the filler manager join the catalog

Date: 2026-12
Files: `internal/catalog/metadata_provider/` (was `internal/api/metadata_provider/`), `internal/catalog/fillermanager/` (was `internal/library/fillermanager/`), every package that imported them (`internal/core/`, `internal/plugin/`, `internal/handlers/`, `internal/library/`, `internal/torrents/`, `internal/torrentstream/`, `internal/debrid/client/`, `internal/directstream/`, `internal/mediacore/`, `internal/mpvcore/`, `internal/videocore/`, `internal/nakama/`, `internal/playlist/`, `internal/testmocks/`, `internal/extension_repo/`), `codegen/generated/`, `internal/extension_repo/goja_plugin_types/app.d.ts`, `internal/modules/catalog/README.md`, `docs/architecture/overview.md`, `AGENTS.md`

## 2026-12 (metadata provider, fillers and the catalog's tables, refactor step S-17b, phase 5)

- **Two packages move to the catalog side** with `git mv`, unchanged except for import paths:
  the episode metadata provider (`internal/api/metadata_provider` →
  `internal/catalog/metadata_provider`) and the filler manager (`internal/library/fillermanager`
  → `internal/catalog/fillermanager`). They wait in `internal/catalog/`, next to the other
  provisional catalog packages, and not in `internal/modules/catalog/infrastructure/`: 17 legacy
  packages hold a metadata provider and `core` builds the filler manager, and code outside a
  module may import only its `contracts`.
- **The catalog's tables stay where they are.** `accounts`, `mals`, `media_fillers`,
  `media_metadata_parents`, `custom_source_collections`, `custom_source_identifiers`
  (seanime.db) and `media_snapshots` (profiles.db) keep their models, repositories and
  migrations in `internal/database/` and `internal/profiles/`: one `AutoMigrate` in
  `database/db` that `core.NewApp` runs (also from `mobile/`), methods of the shared
  `db.Database` (with the filler cache in its fields), the numbered profiles.db migrations, and
  legacy callers. `internal/profiles/metadata` (the `media_snapshots` service) uses GORM, an
  inherited archtest exception that a moved package doesn't keep. The table-by-table map and
  what each one needs is in `internal/modules/catalog/README.md`.
- The TypeScript types don't change; only file paths in `codegen/generated/*.json` and in the
  plugin type comments (`app.d.ts`), and the order of some JSON entries, changed. Nothing changes
  for the user.
