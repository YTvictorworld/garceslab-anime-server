# Issue reports (parked)

**Parked** in refactor step S-16a (#51): switched off, with only this skeleton left. It was
Seanime's way to collect a bug report for its developers; Garceslab Anime's bugs are reported as
GitHub issues with the server's own log files, so it wasn't used.

## What it did

- The web's issue recorder (Settings → Logs, and the command palette) recorded what the user did
  for a while: clicks, network calls, React Query state, console lines, navigation, WebSocket
  messages, screenshots and an rrweb session.
- `POST /api/v1/report/issue` sent that to the server, which added its own logs, the settings
  and the server status (anonymized: user name, home folder, passwords and API keys removed), the
  local files when the issue was about the anime library, removed duplicate lines, and kept the
  report in memory.
- `GET /api/v1/report/issue/download` gave the report as `issue_report_<date>.zip`;
  `POST /api/v1/report/issue/decompress` read such a zip back for the web's report viewer
  (`/issue-report`).

## What is left

- `contracts/`: the `Reports` interface a new implementation must offer and the report types
  (`IssueReport`, `ClickLog`, `NetworkLog`, ...), with the same names and JSON, so the generated
  types `Report_*` don't change.
- `module.go`: the switched-off implementation (`Reports()` returns `ErrParked`) and the module
  `internal/host` lists, which mounts the routes.
- `webapi/`: the same three routes; each answers `501` with
  `{"error": "Issue reports: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
- No tables, no settings.
- **Not parked:** the anonymizer the log viewer uses (`GET /api/v1/log/*` and
  `GET /api/v1/logs/latest` hide the user name, home folders and secrets). It moved unchanged to
  `internal/util/anonymize`.

## TODO to bring it back

Future work: [#133](https://github.com/YTvictorworld/garceslab-anime-server/issues/133) (all parked features: [#145](https://github.com/YTvictorworld/garceslab-anime-server/issues/145)).

1. Decide whether it is worth it next to GitHub issues and the server's log files (and the
   per-session logs, PLAN §4.6 bis).
2. Make it a module (`internal/modules/reports`): `contracts.Reports` here becomes its contract;
   building the report (logs, status, deduplication) goes in `application/`, the zip format in
   `infrastructure/`, with tests.
3. Redact with the shared redactor (`internal/shared/logging`, PLAN §4.6 bis) instead of its own
   list, so no secret reaches the file (debrid links, passkeys).
4. Read the settings through the settings store passed in, never from `core.App`.
5. Make the routes answer again and remove issue reports from the parked list in
   `docs/architecture/overview.md`.

## The old code

Everything is under the git tag
[`before-parking`](https://github.com/YTvictorworld/garceslab-anime-server/tree/before-parking)
(commit `66b79a97`):

- `internal/report/report.go` (the types, now in `contracts/`, and `NewIssueReport`: reads the
  log files, redacts), `internal/report/repository.go` (`Repository`: save, keep, anonymize),
  `internal/report/dedup.go` (removes duplicate lines).
- `internal/handlers/report.go` (the three handlers, now in `webapi/`; zip in and out).
- `internal/core/app.go` (`ReportRepository` field).
- The web: `seanime-web/src/app/(main)/_features/issue-report/issue-report.tsx` (the recorder) and
  `seanime-web/src/app/issue-report/page.tsx` (the viewer).
