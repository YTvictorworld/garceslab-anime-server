# The TV can read each episode's own resume position (#360)

Date: 2026-12
Files: `internal/modules/library/webapi/continuity.go`, `internal/modules/library/webapi/web.go`, `internal/modules/library/contracts/continuity/continuity.go`, `internal/modules/library/application/continuity/`, `internal/modules/library/infrastructure/sqlite/history.go`, `codegen/generated/`, `seanime-web/src/api/generated/`, `internal/events/endpoints.go`, `docs/features/episode-resume-positions.md`

## 2026-12 (per-episode resume positions, #360)

- **New read-only routes** `GET /api/v1/continuity/episodes/{mediaId}` and
  `GET /api/v1/continuity/episodes?mediaIds=…` (`internal/modules/library/webapi/continuity.go`):
  Seanime's watch history keeps one position per anime (the last episode opened), so opening
  another episode replaced it and the TV lost the position of the episode watched before. The
  per-profile store already kept one position per episode (`episode_progress`); these routes
  return it for the current profile, sorted by episode number, at most 100 anime per request,
  empty when watch continuity is off. Same checks as the other continuity routes; nothing is
  written. The contract gets `EpisodeProgress`, `EpisodeProgressByMedia`, the optional
  `EpisodeProgressStore` and `Manager.GetEpisodeProgressCtx`; the store `EpisodeProgressFor`.
  See `../../docs/features/episode-resume-positions.md`; tests in
  `internal/host/continuity_episodes_test.go`, `infrastructure/sqlite/episode_progress_test.go`,
  `application/continuity/episode_progress_test.go`, `webapi/continuity_test.go` and the route
  goldens.
