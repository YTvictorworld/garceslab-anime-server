# Resume position of each episode
<!-- summary: The per-episode resume positions of the current profile (GET /api/v1/continuity/episodes), for the TV to resume every episode where it was left -->

The watch history ("continue watching") keeps **one** saved position per anime: the last
episode opened. Opening another episode replaces it, even for a few seconds, so the position of
the episode watched before is lost there. The server also keeps **one position per episode**
and per profile (the `episode_progress` table of `profiles.db`), and these two routes return it,
so the TV can resume every episode where it was left (#360, TV #122).

## The routes

Both are read-only (they write nothing, not even to the profile audit log) and answer for the
**current profile only**: one profile never sees another's positions. They sit next to the other
watch history routes (`/api/v1/continuity/…`) and get the same checks: sign-in or a trusted
local origin, the profile token (`PROFILE_REQUIRED` without it when profiles are enforced),
strict mode and lockdown.

### One anime

```
GET /api/v1/continuity/episodes/{mediaId}
```

`mediaId` is the AniList anime ID (a whole number from 1 to 2147483647; anything else answers
`400`). The answer is the anime's episodes with a saved position, sorted by episode number:

```json
{ "data": [
  { "episodeNumber": 5, "positionSec": 30,  "duration": 1400, "completed": false, "updatedAt": 1766000000 },
  { "episodeNumber": 6, "positionSec": 700, "duration": 1400, "completed": false, "updatedAt": 1765999000 }
] }
```

### Several anime

```
GET /api/v1/continuity/episodes?mediaIds=1001,1002,1003
```

`mediaIds` is a comma-separated list of AniList anime IDs: at most **100 different IDs**
(repeats count once, empty items are skipped, spaces around an ID are fine). An invalid ID or
more than 100 answers `400`. Every requested ID is a key of the answer, with an empty list when
it has no saved position:

```json
{ "data": {
  "1001": [ { "episodeNumber": 6, "positionSec": 700, "duration": 1400, "completed": false, "updatedAt": 1765999000 } ],
  "1003": []
} }
```

A missing or empty `mediaIds` answers `{ "data": {} }`.

### The fields

| Field | Meaning |
|---|---|
| `episodeNumber` | The episode |
| `positionSec` | The last saved playback time, in seconds |
| `duration` | The episode's duration, in seconds (0 when the player didn't know it) |
| `completed` | `true` once the episode was watched to 90 % of its duration; it stays `true` when the episode is watched again from the start |
| `updatedAt` | When the position was last saved, in Unix seconds |

The positions are saved by the same requests as the watch history (`PATCH
/api/v1/continuity/item` and the server-side players); removing an anime from the history
removes its positions too.

### Empty lists

The lists are empty (never `null`) when:

- the profile's **watch continuity** setting is off (`library.enableWatchContinuity`), like
  `/continuity/history` and `/continuity/item/{id}`;
- nothing was watched yet;
- the server keeps the upstream global history (no local profiles runtime, e.g. the mobile
  server): it has no per-episode positions.

## Generated types

The TV and the web get them from codegen (`seanime-web/src/api/generated/`):

- `types.ts`: `Continuity_EpisodeProgress` (one episode) and
  `Continuity_EpisodeProgressByMedia` (`Record<number, Array<Continuity_EpisodeProgress>>`);
- `endpoints.ts`: `API_ENDPOINTS.CONTINUITY.GetContinuityEpisodeProgress` and
  `API_ENDPOINTS.CONTINUITY.GetContinuityEpisodeProgressBatch`;
- `endpoint.types.ts`: `GetContinuityEpisodeProgress_Variables` (`mediaId`).

## Code and tests

- Routes: `internal/modules/library/webapi/continuity.go` (mounted in `web.go`).
- Contract: `EpisodeProgress`, `EpisodeProgressByMedia`, `EpisodeProgressStore` and
  `Manager.GetEpisodeProgressCtx` in `internal/modules/library/contracts/continuity`; the
  manager's part in `application/continuity/episode_progress.go`.
- Storage: `HistoryStore.EpisodeProgressFor` in
  `internal/modules/library/infrastructure/sqlite/history.go` (one query per request).
- Tests: `internal/host/continuity_episodes_test.go` (two profiles, continuity off, empty,
  validation, no writes), `infrastructure/sqlite/episode_progress_test.go`,
  `application/continuity/episode_progress_test.go`, `webapi/continuity_test.go`, and the route
  goldens (`internal/host/testdata/`, `mobile/testdata/`).
