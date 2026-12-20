# The startup log says when there is no AniList account (#179)

Date: 2026-12
Files: `internal/core/modules.go`, `internal/core/anilist_account_log_test.go`

## 2026-12 (startup log without an AniList account, #179)

- **"Authenticated to AniList" only with a real account** (`InitOrRefreshAnilistData`,
  `internal/core/modules.go`): Seanime logged "app: Authenticated to AniList" every time it
  loaded the account, also when there was none (or the local profiles were on) and the user was
  the simulated one without a token, so nothing had been authenticated. It now logs "app: No
  AniList account, running with a simulated user" in that case, and the old line only for a real
  account. The log after a real AniList login is unchanged. Regression test:
  `TestLogAnilistAccount` in `anilist_account_log_test.go` (fails before the fix, passes after).
