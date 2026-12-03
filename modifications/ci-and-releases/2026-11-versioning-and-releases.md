# Own version number and release workflow

Date: 2026-11
Files: `internal/constants/constants.go`, `internal/handlers/status.go`, `internal/core/app.go`, `.github/workflows/release.yml`, `.github/scripts/release-check.sh`, `docs/releases/releasing.md`

## 2026-11 (versioning and releases)

- **Own version** (`internal/constants/constants.go`, `internal/handlers/status.go`,
  `internal/core/app.go`): Garceslab Anime has its own version, `GarceslabVersion` (starting
  at 1.0.0), returned as `garceslabVersion` in the status response and logged at startup.
  Seanime's `Version` (3.10.5) is unchanged, because extensions, Nakama, config migrations
  and the TV app compare it.
- **Release workflow** (`.github/workflows/release.yml`, `.github/scripts/release-check.sh`
  with its tests): it can be run from `main` with a version (it then creates the tag), and it
  fails with a message instead of skipping when it is run without `confirm = publish`, from
  another branch or with a version that doesn't match. See `docs/releases/releasing.md`.
