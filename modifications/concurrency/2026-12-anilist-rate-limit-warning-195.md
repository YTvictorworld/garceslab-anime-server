# The AniList rate-limit warning no longer races between requests (#195)

Date: 2026-12
Files: `internal/api/anilist/client.go`, `internal/api/anilist/rate_limit_warning_race_test.go`, `docs/development/testing.md`

## 2026-12 (the AniList rate-limit warning no longer races between requests, #195)

- **AniList client** (`internal/api/anilist/client.go`): every request that AniList rate-limits
  calls `notifyAniListRateLimit`, which read and wrote the time of the last "rate limited" toast
  (a plain `time.Time` package variable) without a lock: a data race when several requests are
  limited at once. The time is now an `atomic.Int64`, and `claimRateLimitWarning` lets one caller
  at a time claim the toast (one per 10 seconds, as before; concurrent callers no longer send it
  twice).
- **Test:** `rate_limit_warning_race_test.go` calls the notification from 16 goroutines under
  `-race` and checks only one toast is claimed per 10 seconds.
