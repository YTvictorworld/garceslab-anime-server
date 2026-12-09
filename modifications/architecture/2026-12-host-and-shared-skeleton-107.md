# The server starts through internal/host, with shared HTTP, logging and event bus packages (#107)

Date: 2026-12
Files: `main.go`, `internal/host/` (was `internal/server/`), `internal/handlers/routes.go`, `internal/handlers/response_httpx_test.go`, `internal/handlers/routes_modules_test.go`, `internal/shared/eventbus/`, `internal/shared/httpx/`, `internal/shared/logging/`, `internal/archtest/legacy_allowlist.txt`, `codegen/generated/public_structs.json`, `docs/architecture/overview.md`, `docs/architecture/archtest.md`, `CONTRIBUTING.md`, `AGENTS.md`, `modifications/README.md`

## 2026-12 (refactor step S-06, #107)

Nothing changes for people using the app: same start order, flags, configuration, signals,
shutdown, routes and log lines.

- **Startup moves to `internal/host`** (`main.go`, `internal/host/run*.go`, moved with `git mv`
  from Seanime's `internal/server/server*.go`): `main.go` calls `host.Run` instead of
  `server.StartServer`. `host` is the composition root of the refactor: it defines the
  `Module` interface (`Name`, `Routes`, `Start`, `Stop`), the list of active modules (empty
  until the first module moves) and the bridge from `core.App` to the modules' dependencies
  (`legacy.go`). The modules' routes are mounted under the same `/api/v1` group and middleware as
  Seanime's; they start before the HTTP server, and stop (in reverse order, before the event bus
  closes) when the self-updater takes over. Tests: `internal/host/moduleset_test.go` and the
  startup smoke test `internal/host/run_test.go`, which starts the real server on an empty data
  folder, calls `/api/v1/status`, sends SIGTERM and checks the exit code and the log file
  (Seanime's startup had no tests).
- **`handlers.InitRoutesWithModules`** (`internal/handlers/routes.go`): Seanime's `InitRoutes`
  plus a callback at the end that receives the `/api/v1` group; `InitRoutes` calls it with no
  callback, so the routes are the same. Test: `internal/handlers/routes_modules_test.go` (a
  module route sits behind the server password like the others).
- **`internal/shared/eventbus`**: the in-process bus for events between modules, with written
  delivery rules (publishing never blocks; a full buffer drops the oldest event or keeps only the
  latest, as chosen when subscribing, and counts and logs it; only events published after
  subscribing arrive; order per publisher and topic; nothing arrives after unsubscribing and
  there is never a send on a closed channel). It replaces nothing yet; it is what the modules
  will use instead of buses like `extension.UnifiedBank` (#72). Tests in `bus_test.go`, run with
  `-race -count=500`.
- **`internal/shared/httpx`** (the API's `{"data"}` / `{"error"}` answers and the status code of
  an error, the same as Seanime's `RespondWithData`/`RespondWithError`; a test in
  `internal/handlers/response_httpx_test.go` keeps them byte for byte identical) and
  **`internal/shared/logging`** (a logger per module and `RedactURL`, which logs only the scheme
  and host of a provider link). Nothing existing uses them yet.
- **Architecture test**: the exception `core internal/server internal/core` is gone (25 left),
  since `internal/host` may use `core.App` as the bridge. `codegen/generated/public_structs.json`
  lists the new exported Go types; the TypeScript types of the web and the TV don't change.
