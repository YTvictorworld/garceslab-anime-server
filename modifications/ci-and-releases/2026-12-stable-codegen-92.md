# Generated API types that don't depend on where the code is, and a CI check that they are committed (#92)

Date: 2026-12
Files: `codegen/main.go`, `codegen/generated/`, `seanime-web/src/api/generated/`, `codegen/internal/type_prefixes.go`, `codegen/internal/generate_handlers.go`, `codegen/internal/generate_structs.go`, `codegen/internal/generate_types.go`, `codegen/README.md`, `scripts/codegen-check.sh`, `.github/workflows/ci.yml`, `docs/development/codegen.md`

## 2026-12 (stable codegen, #92)

- **Type prefixes by import path** (`codegen/internal/type_prefixes.go`): Seanime's codegen
  named every TypeScript type after the Go package name. Packages in `internal/modules/<module>/`
  now take their prefix from a table of import paths, one row per module, because names like
  `domain` or `webapi` repeat in every module. Every other package keeps Seanime's rule by
  package name. A module without a row, two route files with the same name, or two types with
  the same TypeScript name stop codegen with an error. The generated files are byte-identical
  before and after this change.
- **Handlers from modules** (`codegen/main.go`, `codegen/internal/generate_handlers.go`):
  route handlers are read from `internal/handlers/` and from every
  `internal/modules/<module>/webapi/`.
- **Stable codegen in CI** (`scripts/codegen-check.sh`, `.github/workflows/ci.yml`): the Go job
  runs codegen and fails if the committed generated files differ from what it produces. Files
  that earlier changes hadn't regenerated were committed. See
  [docs/development/codegen.md](../../docs/development/codegen.md); tests in
  `codegen/internal/type_prefixes_test.go`.
