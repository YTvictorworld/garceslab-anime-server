# Episode tags module

CANON / FILLER / RECAP / MIX tags for episodes, from MyAnimeList data
(`GET /api/v1/anime/episode-tags/{id}`; see `docs/features/episode-tags.md`). Why each folder exists:

- `module.go`: the wiring that `internal/host` calls; builds the module from its `Deps` (configuration included: host reads the environment, the module never does).
- `contracts/`: what the API and other modules may use (`Service`, `Response`), so nobody depends on how the tags are made.
- `domain/`: the rules (what kind an episode is, which statuses count as airing) and one anime's data, shared by every other layer, without network or disk.
- `application/`: the use cases (answer from the cache, fetch in the background, AniList id to MAL id) and `ports.go`, so they are tested with fakes instead of HTTP and files.
- `infrastructure/jikan/`: the Jikan-compatible APIs (pacing, failover, cooldowns); the application's `Fetcher`.
- `infrastructure/filecache/`: the JSON files in `<data dir>/episode-tags`, with the file format as its own type (`fileEntry`; `testdata/` locks its bytes); the application's `Cache`.
- `webapi/`: the HTTP handler, kept apart from the use cases; codegen reads the module's endpoints from this folder.
