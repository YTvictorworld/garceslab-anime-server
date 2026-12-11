# Codegen reads only real API routes (#117)

Date: 2026-12
Files: `codegen/internal/generate_handlers.go`, `codegen/internal/generate_handlers_test.go`, `codegen/internal/type_prefixes_test.go`, `codegen/generated/handlers.json`, `seanime-web/src/api/generated/endpoint.types.ts`, `internal/handlers/routes.go`, `internal/handlers/routes_modules_test.go`, `internal/handlers/response_httpx_test.go`, `internal/modules/episodetags/README.md`, `docs/development/codegen.md`

## 2026-12 (codegen, #117)

Nothing changes for people using the app, the web or the TV: the generated TypeScript types and
endpoints are the same.

- **Codegen** (`codegen/internal/generate_handlers.go`, Seanime code): Seanime read every
  function with a doc comment in `internal/handlers` as a route handler, test files included.
  Now a function is an endpoint only with an `@route` comment, and `_test.go` files are skipped.
  71 entries leave `codegen/generated/handlers.json` (helpers, tests, and stream handlers
  without `@route`), and 13 empty sections leave the web's `endpoint.types.ts`. Test:
  `generate_handlers_test.go` (fails with the old rule). See `docs/development/codegen.md`.
- The S-08 test that locked the old rule for `internal/handlers` (`TestGenerateHandlers_ModuleWebapiReadsOnlyRoutes`) is removed; the new test covers both kinds of folders.
- Three notes in `internal/handlers` that explained why a comment sat inside a function body
  are gone: the reason no longer applies.
