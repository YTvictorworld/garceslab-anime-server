# The anime library package is split into the catalog model and the local file type (#172)

Date: 2026-12
Files: `internal/catalog/anime/` (was `internal/library/anime/`), `internal/releases/localfile/` (`localfile.go`, `localfile_helper.go`, `localfile_wrapper.go`, `test_helpers.go` and their tests, from `internal/library/anime/`), `codegen/internal/generate_structs.go`, `codegen/internal/generate_hook_events_handlers.go`, `codegen/generated/`, `seanime-web/src/api/generated/types.ts`, `internal/extension_repo/goja_plugin_types/app.d.ts`, every package that imported `internal/library/anime`, `docs/architecture/overview.md`, `docs/development/testing.md`, `internal/profiles/HOOKS.md`, `internal/parked/autodownloader/README.md`

## 2026-12 (refactor step S-17a, #172)

Nothing changes for people using the app: the library, entry, schedule and continue-watching
endpoints give the same answers, byte for byte (Docker image of `main` against the branch).

- **The anime and episode model** (entries, episodes, the library collection, the schedule,
  missing and upcoming episodes, playlists, `NormalizedMedia`) moved with `git mv` from
  Seanime's `internal/library/anime` to `internal/catalog/anime`, on the catalog side. The package
  is still called `anime`.
- **`LocalFile` and its helpers** (`LocalFileWrapper`, the list helpers, `NewTestLocalFiles`)
  moved to `internal/releases/localfile`, package `localfile`. The refactor plan gives the type to
  `releases` (S-14 turns it into a `releases` type).
- **The catalog no longer imports the library**: `api/animeofflinedb` and `library/fillermanager`
  imported `internal/library/anime`, which made a catalog ↔ library cycle between folders.
- Both folders are transitional and sit outside `internal/modules`: they still import legacy
  packages (`api/anilist`, `hook`, `util`, `library/filesystem`), which `archtest` forbids inside a
  module. S-17b moves the model into the `catalog` module.
- **Generated types keep their names** (`Anime_Entry`, `Anime_LocalFile`…): codegen's frozen
  table of prefixes by package name gets one row, `localfile` → `Anime_`, which S-14 removes.
  The model keeps `LocalFileType` as an alias of `localfile.LocalFileType` for `Episode.Type`:
  codegen makes a field with a package-qualified type optional, which would have turned `type`
  into `type?` in TypeScript. The declarations in `types.ts` and `app.d.ts` are identical; only
  the file paths in comments and the section of the `Anime_LocalFile*` types change.
- The characterization tests of #170 moved with the code; only imports and package names
  changed. The `LocalFile` tests use a copy of the two local-file helpers of
  `characterization_fakes_test.go` (test helpers can't be shared between packages).
