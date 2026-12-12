# Library explorer (parked)

**Parked** in refactor step S-16a (#51): switched off, with only this skeleton left. It works on
the local library (files on the server's disk), which Garceslab Anime doesn't use: everything is
streamed through debrid.

## What it did

- A drawer of the web (home page → local library menu → "Library explorer") showed the library
  folders as a tree: each folder with how many files it has and how many are matched to an anime,
  each file with its local file data (anime, episode). Folders loaded lazily.
- `GET /api/v1/library/explorer/file-tree` returned the tree (cached; rebuilt from the disk and the
  saved local files), `POST /api/v1/library/explorer/file-tree/refresh` rebuilt it, and
  `POST /api/v1/library/explorer/directory-children` loaded one folder (only inside a library
  folder). All three were refused to remote clients in strict mode.
- From the tree, the user could rename files and change their metadata in bulk ("super update").

## What is left

- `contracts/`: the `Explorer` interface a new implementation must offer and the tree types
  (`FileTreeJSON`, `FileTreeNodeJSON`, `NodeKind`), with the same names and JSON, so the generated
  types `LibraryExplorer_*` don't change.
- `module.go`: the switched-off implementation (`Explorer()` returns `ErrParked`) and the module
  `internal/host` lists, which mounts the routes.
- `webapi/`: the same three routes; each answers `501` with
  `{"error": "Library explorer: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
- No tables, no settings.
- **Not parked yet:** renaming files and changing their metadata in bulk
  (`PATCH /api/v1/library/local-files/super-update`, `internal/library_explorer/superupdate.go`).
  It is a local files action, its route sits in `internal/handlers/localfiles.go` with the other
  local file routes, and its request type is `LibraryExplorer_SuperUpdateFileOptions`; it goes with
  the local library scanner (S-16b). The web only offers it from the explorer, so in practice it
  can't be reached any more.

## TODO to bring it back

Future work: [#134](https://github.com/YTvictorworld/garceslab-anime-server/issues/134) (all parked features: [#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. Decide whether it is worth it: only useful with a local library (scanner, parked in S-16b).
2. Make it part of the module that owns the local files (`library`, S-17) or its own module:
   `contracts.Explorer` here becomes its contract; walking the folders goes in `infrastructure/`,
   building and hydrating the tree in `application/` (with the local files and the anime
   collection asked through their owners' contracts), with tests on a temporary folder.
3. Keep the strict-mode check (local clients only) and the "only inside a library folder" check.
4. Bring "super update" with it (or into the local files module), with its tests.
5. Make the routes answer again and remove the library explorer from the parked list in
   `docs/architecture/overview.md`.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`):

- `internal/library_explorer/explorer.go` (`LibraryExplorer`: cache, library paths, anime
  collection, `GetFileTree`, `LoadDirectoryChildren`, `Refresh`),
  `internal/library_explorer/filetree.go` (building and hydrating the tree; its JSON types are now
  in `contracts/`).
- `internal/handlers/library_explorer.go` (the three handlers, now in `webapi/`).
- Callers: `internal/core/modules.go` (created it, passed the library paths on every settings
  change), `internal/core/anilist.go` and `internal/core/profiles.go` (passed the anime
  collection).
- The web: `seanime-web/src/app/(main)/_features/library-explorer/` and the menu entry in
  `seanime-web/src/app/(main)/_features/home/home-toolbar.tsx`.
