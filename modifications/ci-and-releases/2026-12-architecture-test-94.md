# An architecture test that fails CI when code breaks the module rules (#94)

Date: 2026-12
Files: `internal/archtest/`, `scripts/archtest-allowlist-check.sh`, `scripts/archtest-allowlist-check_test.sh`, `.github/workflows/ci.yml`, `.gitignore`, `docs/architecture/archtest.md`, `docs/README.md`, `CONTRIBUTING.md`, `AGENTS.md`

## 2026-12 (architecture test, #94)

- **Architecture test** (`internal/archtest/`): a Go test, run by every `go test ./...`, that
  reads the imports and some of the code of every package and fails when code breaks the rules
  of the new layout (`internal/modules/<module>/{module.go,contracts,domain,application,infrastructure,webapi}`,
  `internal/host`, `internal/shared`, `internal/parked`): layers inside a module, modules talking
  only through `contracts`, only `internal/host` wiring modules and using parked code, nothing new
  on `internal/core`, GORM only in `infrastructure`, `shared/sqlitex` and parked models, no GORM
  tags in ports and contracts, SQL strings that don't name another owner's tables
  (`table_owners.txt`), no package-level variables and files of at most 800 lines in modules.
  Seanime had no such check. Tests in `internal/archtest/rules_test.go` build small fake
  repositories with one broken rule each. See
  [docs/architecture/archtest.md](../../docs/architecture/archtest.md).
- **Inherited exceptions that only shrink** (`internal/archtest/legacy_allowlist.txt`,
  `scripts/archtest-allowlist-check.sh`, `.github/workflows/ci.yml`): Seanime code that already
  breaks a rule (26 entries: `internal/core` users and GORM users) is listed. A stale entry fails
  the test, and on a pull request CI fails if the list gains an entry compared with the base
  branch. Tests in `scripts/archtest-allowlist-check_test.sh`.
