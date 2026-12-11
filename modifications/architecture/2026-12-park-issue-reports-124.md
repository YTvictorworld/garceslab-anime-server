# The issue recorder is parked (#124)

Date: 2026-12
Files: `internal/parked/report/`, `internal/report/` (removed), `internal/handlers/report.go` (moved), `internal/handlers/routes.go`, `internal/handlers/status.go`, `internal/util/anonymize/`, `internal/core/app.go`, `internal/host/parked.go`, `codegen/`

## 2026-12 (refactor step S-16a, #124)

The web's "record an issue" tool can no longer save or download a report: the server answers
that the feature is parked. Bugs are reported as GitHub issues with the server's log files.

- **Removed** (Seanime code, kept under the git tag `before-parking`): `internal/report` (building,
  deduplicating and keeping the report) and `core.App.ReportRepository`.
- **Kept:** the anonymizer of the log viewer (`GET /api/v1/log/*`, `GET /api/v1/logs/latest`)
  moved unchanged from `internal/report/repository.go` to `internal/util/anonymize`, with a test
  of what it hides (`anonymize_test.go`).
- **`internal/parked/report`** (the skeleton, see its `README.md`): `contracts/` keeps the report
  types with the same names and JSON and a `Reports` interface; `module.go` is the switched-off
  implementation (`ErrParked`) that `internal/host` lists; `webapi/` keeps the three
  `/api/v1/report/issue*` routes, which answer `501` with code `feature_parked`.
- **Codegen**: the generated TypeScript types (`Report_*`) don't change; `types.ts` and
  `endpoint.types.ts` only change comments (file paths, the section header).
