# The episode tags cache file format moves to the storage code (#121)

Date: 2026-12
Files: `internal/modules/episodetags/domain/tags.go`, `internal/modules/episodetags/infrastructure/filecache/`, `internal/modules/episodetags/README.md`, `codegen/generated/public_structs.json`, `docs/architecture/overview.md`, `CONTRIBUTING.md`, `AGENTS.md`

## 2026-12 (refactor, question 19 (d) of the plan, #121)

Nothing changes for people using the app: the cache files in `<data dir>/episode-tags` keep the
same format, byte for byte, and existing caches are read as before.

- **`infrastructure/filecache`** (Garceslab Anime code) has its own type for the file,
  `fileEntry`, with the same fields, tags and order as before, mapped to and from
  `domain.Entry`; **`domain.Entry`** has no `json:` tags any more. Rule written down in
  CONTRIBUTING, AGENTS and `docs/architecture/overview.md`: persisted formats live in
  `infrastructure/` with their own type, and `domain` has no storage tags.
- Tests in `format_test.go` with fixtures in `testdata/` (a real file written by the server built
  from `main`, and a "not on MyAnimeList" file written by the earlier code): they load, and saving
  them again writes the same bytes.
