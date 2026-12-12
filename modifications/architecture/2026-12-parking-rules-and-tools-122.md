# Rules and tools for parked features (#122)

Date: 2026-12
Files: `internal/archtest/`, `codegen/internal/type_prefixes.go`, `codegen/internal/generate_handlers.go`, `codegen/generated/public_structs.json`, `internal/shared/parking/`, `docs/architecture/archtest.md`, `docs/architecture/overview.md`, `docs/development/codegen.md`

## 2026-12 (refactor step S-16a, first pull request, #122)

Nothing changes for people using the app. This prepares the parking of the Seanime features this
project doesn't use (see `../../docs/architecture/overview.md`, "Parking a feature").

- **Architecture test** (`internal/archtest`, Garceslab Anime code): the `parked` rule now says
  that only `internal/host` imports a parked feature, and only its root (`module.go`) and its
  `models`; a skeleton never imports another parked feature; and a skeleton has `module.go`, a
  `README.md` and only the folders `contracts/`, `webapi/` and `models/`. `internal/parked` can't
  be listed in `legacy_allowlist.txt`. Tests in `rules_test.go`, one failing case per check.
- **Codegen** (`codegen/internal/type_prefixes.go`, `generate_handlers.go`, Seanime code): route
  handlers are also read from `internal/parked/<feature>/webapi/` (only functions with `@route`,
  no test files), and the types of `internal/parked/<feature>/...` are named by path with a row of
  `moduleTypePrefixes`, as in `internal/modules`. A skeleton's `contracts` keeps the TypeScript
  names its types had (`Report_IssueReport`, ...). Tests in `type_prefixes_test.go`; see
  `../../docs/development/codegen.md`. The generated TypeScript files don't change;
  `public_structs.json` gains the new `parking.Response`.
- **`internal/shared/parking`** (Garceslab Anime code): `ErrParked`, `Error(feature)` and
  `Respond(c, feature)`, the `501 Not Implemented` answer every route of a parked feature gives:
  `{"error": "<feature>: this feature is parked in Garceslab Anime", "code": "feature_parked"}`.
