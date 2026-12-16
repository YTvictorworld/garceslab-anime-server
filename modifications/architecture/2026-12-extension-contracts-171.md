# The extension contracts move to their own package (#171)

Date: 2026-12
Files: `internal/modules/extensions/`, `internal/extension/` (what stays: the custom source contract, `hibike/customsource`, `hibike/tracker`), `internal/hook_resolver/` (moved), every Go file that imported them (import path only), `codegen/internal/type_prefixes.go`, `codegen/internal/generate_structs.go`, `codegen/generated/`, `seanime-web/src/api/generated/types.ts`, `internal/extension_repo/goja_plugin_types/app.d.ts`, `docs/architecture/overview.md`, `docs/development/codegen.md`, `docs/development/testing.md`, `AGENTS.md`

## 2026-12 (refactor step S-18a, #171)

Nothing changes for people using the app, for extensions or for plugins: the same types, the same
JSON and the same hook events, now in the package where the later steps expect them.

- **Moved with `git mv`** (Seanime code) into `internal/modules/extensions/contracts`:
  `internal/extension` (extension types, plugin manifest and permissions, the provider wrappers,
  the extension bank), `internal/extension/hibike/{torrent,manga,onlinestream}` and the shared
  hibike file, and `internal/hook_resolver`. Package names didn't change, so the other files only
  change their import path (`extension "seanime/internal/modules/extensions/contracts"`). The
  extension and plugin runtime (`internal/extension_repo`, `internal/plugin`, `internal/goja`)
  doesn't move (S-18b). See `internal/modules/extensions/README.md`.
- **Small changes the architecture test asks for** (`docs/architecture/archtest.md`; a
  `contracts` package imports no legacy code and has no package variables):
  - the extension bank keeps its extensions in its own small map (`bank_map.go`) instead of
    `util/result.Map`, with the same behaviour; `bank_map_test.go` locks it (the same test passes
    on the old map); the unused `GetExtensionMap` is gone;
  - the plugin permission names are constants instead of variables (same values);
  - the unused `hibiketorrent.Resolutions` variable is gone.
- **Stays in `internal/extension`:** the custom source contract and `hibike/customsource` and
  `hibike/tracker` use AniList's types, which have no contracts package yet; they move with the
  `catalog` step (S-17b). Files that use both import it as `customsourceext`. The bank test now
  uses a torrent provider wrapper with the custom source type (the bank only looks at the type).
- **Codegen:** prefix rows for the module (`Extension_`, `HibikeTorrent_`, `HibikeManga_`,
  `HibikeOnlinestream_`, and none for the shared hibike file and `hook_resolver`, as before); the
  three hibike rows leave the frozen table. The 449 TypeScript types are the same; only the
  `Filepath`/`Package` comments and the section of the moved types change in `types.ts`, and two
  `Filepath` comments in the plugins' `app.d.ts`. See `docs/development/codegen.md`.
