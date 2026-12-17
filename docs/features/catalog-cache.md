# Catalog cache: AniList answers from memory and catalog-cache.db first
<!-- summary: The two-level, cache-first AniList cache of catalog data (memory LRU and catalog-cache.db): what it keeps, for how long, and how to watch it -->

The server keeps AniList's catalog answers (an anime or a manga, its details and relations,
studios, searches, airing schedules) and answers from them first, so pages load without waiting
for AniList and the server stays further from AniList's limit (about 90 requests a minute).
Refactor plan §4.7 ter and §8.8; issue #203.

## How a catalog read is answered

1. **L1, memory:** a small LRU inside the server (500 answers). Lost on restart.
2. **L2, disk:** the `catalog_cache` table of `catalog-cache.db` in the data folder (its own
   file, never `seanime.db`). It survives restarts, so a restart doesn't start cold.
3. **AniList**, when neither has a fresh answer. The answer is stored in both levels.

- **Identical requests made at the same time** (several people opening the same anime) are one
  AniList request; the others wait for its answer.
- **AniList fails** (or is marked down after several failures): an expired answer is served
  instead of an error, as the old file cache did, **if it expired less than 7 days ago**. Older
  answers are never served, from memory or disk, even before the cleanup deletes them: the
  caller gets AniList's error. While AniList is marked down, an expired answer (inside those 7
  days) is served at once and refreshed in the background.
- **A hung AniList request** ends after 90 s (`FetchTimeout`): the request runs without the
  caller's cancellation, because other callers may be waiting for it, so it needs its own
  deadline. It is longer than one rate-limit wait (AniList's `Retry-After`, often 60 s, plus
  1 s), so a rate-limited request completes; reaching it is not counted as an AniList failure
  (it would otherwise switch the server to "AniList is down" during rate limiting). Stopping the server cancels the requests in flight, and the module's `Stop` waits
  at most until the host's stop timeout.
- Every caller gets its own copy of the answer (the answer is stored as JSON and decoded for each
  read), so code that changes what it gets can't change the cache.
- A logged-in AniList client and an anonymous one don't share answers (a few fields depend on who
  asks). All logged-in clients share one scope (`auth`): accepted, because the server uses one
  central AniList account (refactor plan §4.7 ter).
- The "disable the AniList cache layer" setting also turns this cache off: every read goes to
  AniList.

## What is not cached here

Per-user data keeps its old path, the network-first cache layer
(`internal/catalog/anilistcache`): the user's anime and manga lists (per user name, #185), the
viewer and its stats, list changes and the queue of list changes made while AniList is down, and
raw GraphQL queries (plugins). A search by ids limited to the user's list ("on list") is per-user
too.

## How long answers are kept

The times to live are in `DefaultPolicy`
(`internal/modules/catalog/infrastructure/catalogcache/policy.go`), one place to tune them:

| Kind of answer | Time to live |
|---|---|
| Anime and manga details (relations, characters, staff, recommendations), studios | 24 h |
| A single anime or manga (base, complete, by MyAnimeList id) | 12 h; an airing anime expires 5 min after its next episode airs |
| Searches and lists (browse, search, by ids) | 1 h |
| Airing schedules and "recently aired" | 15 min |

- "Seconds until the next episode" (`timeUntilAiring`) is computed again on every read from the
  airing time, so a cached answer doesn't show a frozen countdown: for a single anime, the
  searches and lists, and every node of the airing schedules and "recently aired" lists.
- "Recently aired" answers are keyed by their airing-time window. Plugins usually ask for a new
  window each time, so they are rarely reused; they keep the 15 min time to live (they are
  small, and the 7-day fallback only serves the same window).
- Expired answers stay on disk **7 days** for the "AniList is down" fallback; the cleanup deletes
  them after that.
- The disk level is kept under **200 MiB** of answers (bytes of JSON): above it, the cleanup
  deletes the least recently used (the later of `last_hit_at` and `fetched_at`), in one pass.

## The database

`catalog-cache.db` is opened with `_pragma=journal_mode(WAL)`, `busy_timeout(5000)` and
`synchronous(NORMAL)` (the `_pragma=` form: the driver ignores mattn-style options, #177). One
table:

| Column | What it holds |
|---|---|
| `bucket` | the kind of answer (`base-anime`, `anime-details`, `list-anime`, `anime-airing-schedule`, …) |
| `key` | `anon` or `auth`, then the request's parameters as JSON (`anon\|[21]`) |
| `value` | the AniList answer, JSON (a BLOB, so its length is in bytes) |
| `fetched_at`, `expires_at` | Unix milliseconds |
| `hits`, `last_hit_at` | how often it was served, and when last (memory hits are counted in memory and written every minute) |

The schema version is kept in `PRAGMA user_version` (now 2). A file with another version, or
none, has its table dropped and created again at startup (it only holds copies of AniList
answers); bump the version when the table changes.

**Deleting the file is safe**: the best way is with the server stopped (delete
`catalog-cache.db-wal` and `catalog-cache.db-shm` with it); the server creates it again, empty,
and it fills up again. If it is deleted while the server runs, the connections already open keep
the deleted file until they are recycled, and a new connection opens a new, empty file: the
table is then created again on the first read or write that misses it, so the cache keeps
working (with what was in the deleted file lost). A file SQLite can't use at all is replaced at
startup. If it can't be created at all, the server starts without it and asks AniList first, as
before.

## Watching it

- **Debug logs** (`catalog cache: Hit (memory)`, `Hit (disk)`, `Miss`, `AniList is down,
  serving an expired answer`) with the bucket and key.
- **A stats line every hour** at info level, after the cleanup: `catalog cache: Stats` with
  memory hits, disk hits, misses, joined requests, expired answers served, AniList errors, rows
  deleted, memory entries and disk rows.
- In code, the catalog module's `CacheStats()` returns the same counters. There is no HTTP
  endpoint for them.
- On the disk level, for example:
  `sqlite3 catalog-cache.db "SELECT bucket, COUNT(*), SUM(hits) FROM catalog_cache GROUP BY bucket"`.

## The old file cache

The network-first layer still keeps the per-user data in its files (`<cache dir>/anilist`). Its
catalog files (`base-anime`, `anime-details`, `list-anime`, …) are no longer read or written,
and **they are left as they are**: they are small (at most 10 list answers and 50 media per kind
outside the user's lists), and keeping them lets an older server version that is put back still
use them. They can be deleted by hand.

## Where the code is

- `internal/modules/catalog/infrastructure/catalogcache`: the cache (`cache.go`: lookup, single
  flight, cleanup, stats; `memory.go`: L1; `disk.go`: L2; `client.go`: the AniList client port;
  `policy.go`: the times to live). Tests in the same folder.
- `internal/modules/catalog/module.go`: `OpenCache` (called by `internal/host` from
  `core.NewApp`), and the module's `Start`/`Stop` run the cleanup and close the database.
- `internal/catalog/anilistcache`: `Health.UseCatalogCache`; `NewCacheLayer` hands out the
  catalog cache's client in front of each cache layer.
