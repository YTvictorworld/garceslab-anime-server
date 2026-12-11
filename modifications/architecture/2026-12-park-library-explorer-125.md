# The library explorer is parked (#125)

Date: 2026-12
Files: `internal/parked/libraryexplorer/`, `internal/library_explorer/` (explorer removed, super update kept), `internal/handlers/library_explorer.go` (moved), `internal/handlers/routes.go`, `internal/core/modules.go`, `internal/core/anilist.go`, `internal/core/profiles.go`, `internal/host/parked.go`, `codegen/`

## 2026-12 (refactor step S-16a, #125)

The web's "Library explorer" drawer (the folder tree of the local library) no longer shows its
tree: the server answers that the feature is parked. Garceslab Anime has no local library.

- **Removed** (Seanime code, kept under the git tag `before-parking`):
  `internal/library_explorer/explorer.go` and `filetree.go` (building, caching and hydrating the
  tree), and the calls in `core` that passed it the library paths and the anime collection.
- **Kept:** renaming local files and changing their metadata in bulk ("super update",
  `PATCH /api/v1/library/local-files/super-update`) in `internal/library_explorer/superupdate.go`,
  unchanged except that it no longer clears the explorer's cache; it goes with the scanner (S-16b).
- **`internal/parked/libraryexplorer`** (the skeleton, see its `README.md`): `contracts/` keeps the
  tree types with the same names and JSON and an `Explorer` interface; `module.go` is the
  switched-off implementation (`ErrParked`) that `internal/host` lists; `webapi/` keeps the three
  `/api/v1/library/explorer/*` routes, which answer `501` with code `feature_parked`.
- **Codegen**: the generated TypeScript types (`LibraryExplorer_*`) don't change; `types.ts` and
  `endpoint.types.ts` only change comments (file paths, the section header).
