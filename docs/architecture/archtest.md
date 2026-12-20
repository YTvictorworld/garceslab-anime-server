# Architecture test (`internal/archtest`)
<!-- summary: The architecture test: the module rules CI checks (layers, contracts between modules, who uses the database), the inherited exceptions that can only shrink, what to do when it fails -->

The server is moving, step by step, to modules with layers (`internal/modules/<module>/…`), one
composition root (`internal/host`), shared technical code (`internal/shared`) and parked
features (`internal/parked`). `internal/archtest` is a normal Go test that fails when code breaks
the rules of that layout. It runs with every `go test ./...`: in `scripts/check.sh`, and in CI's
"Go (vet, test, govulncheck)" job and race detector job.

```sh
go test ./internal/archtest/          # or: scripts/check.sh ./internal/archtest/...
go test -v -run TestArchitecture ./internal/archtest/   # also prints how many exceptions are in use
```

Nothing in it changes how the app behaves.

## The layout it checks

```
internal/modules/<m>/
├── module.go          wiring: New(deps), Routes, Start/Stop, Service(); only internal/host imports it
├── contracts/         what other modules and the API may use (interfaces, structs, events, errors)
├── domain/            rules and entities, no I/O
├── application/       use cases; ports.go declares what they need
├── infrastructure/    adapters: SQLite (GORM), HTTP clients, …; the module's tables live here
└── webapi/            Echo handlers
internal/host/         composition root: the only place that wires modules (and the bridge to core.App)
internal/shared/       technical code shared by everyone, no business rules (sqlitex, httpx, …)
internal/parked/<x>/   parked features: switched-off skeletons (contracts, 501 routes, models, README)
```

A small module may be flat (`module.go`, `service.go`, `contracts/`, `webapi/`). Other folders
inside a module (for example `eval/`) get the rules between modules but no layer rules. The
[architecture overview](overview.md) explains the layout and the order of the refactor.

There is no limit on the length of a file: the style guideline is "a file does one thing; if it
does several, split it" ([CONTRIBUTING.md](../../CONTRIBUTING.md#a-file-does-one-thing)), and the
reviewer judges it. (The first version had a `file-size` rule; it was removed.)

## The rules

Each rule has an id that appears in the failure message and in the exceptions list.

| Id | Rule | Example of what fails |
|---|---|---|
| `domain-imports` | `modules/*/domain` imports only the standard library (without `net`, `os`, `database/*`, `syscall`; `net/url` and `net/netip` are fine) and its own `domain` | `domain` importing GORM, Echo, `net/http`, zerolog or `internal/hook` |
| `contracts-imports` | `modules/*/contracts` imports the standard library, third-party packages (except Echo; GORM has its own rule), its own `domain` and `contracts` subfolders, and **other modules' `contracts`** (only those: never their root, `domain`, `application`, `infrastructure` or `webapi`, nor legacy `internal/...` code) | a `contracts` that imports `application` and makes a cycle, or one that imports Echo |
| `application-imports` | `modules/*/application` doesn't import its own `infrastructure` or `webapi`, nor Echo, nor GORM | a use case that builds an `echo.Context` |
| `webapi-imports` | `modules/*/webapi` doesn't import its own `infrastructure` | a handler that opens the database directly |
| `cross-module` | from another module, or from any code outside the module (legacy code and `internal/host` included), only `modules/<m>/contracts` may be imported | `playback` importing `subtranslate/application`, or `library/infrastructure/sqlite/models` |
| `module-root` | only `internal/host` imports a module's root (`module.go`) | another module calling `subtranslate.New(...)` |
| `parked` | only `internal/host` imports a parked feature, and only its root (`module.go`) and its `models`; a skeleton's folders use each other but never another parked feature. A skeleton is `internal/parked/<x>/` with `module.go`, a `README.md` and only the folders `contracts/` (which may have sub-packages, like a module's), `webapi/` and `models/` (see [Parking a feature](overview.md#parking-a-feature)) | a handler that calls Nakama directly; `host` importing a skeleton's `contracts`; `internal/parked/manga/application/`; a skeleton without `README.md` |
| `core` | nothing new imports `internal/core` (`*core.App`); `internal/host` may, as the bridge | a new module that asks for `*core.App` |
| `shared-imports` | `internal/shared` doesn't import `internal/modules` | `shared/httpx` that knows about profiles |
| `gorm` | GORM (`gorm.io/...`) and its SQLite driver (`github.com/glebarez/sqlite`) only in `modules/*/infrastructure/...`, `internal/shared/sqlitex` and `internal/parked/*/models` | a `webapi` or an `application` with `*gorm.DB` |
| `gorm-types` | `application/` and `contracts/` have no struct fields with a `gorm:"…"` tag (GORM models stay in `infrastructure`) | a port that returns a GORM model |
| `sql-tables` | best effort: an SQL string in `modules/X` doesn't name a table owned by someone else ([table_owners.txt](../../internal/archtest/table_owners.txt)) | `"SELECT … FROM list_entries …"` in `playback` |
| `globals` | no package-level variables in `internal/modules`; `_` checks, sentinel errors (`Err…`, `err…`) and `//go:embed` are fine | `var cache = map[string]int{}` |

Details:

- **Test files** (`*_test.go`) are not checked against the import, GORM and globals rules: tests
  may import testify, fakes or anything they need.
- **Build tags don't hide anything.** The test reads the source files directly, so files behind
  any build tag (an OS tag, for example) are checked too. Files marked `//go:build ignore`,
  `testdata/`, `node_modules/` and folders starting with `.` or `_` are skipped, like the go tool
  does.
- **Data ownership** (PLAN §4.7 bis): only the owner's `infrastructure` reads or writes a table.
  The import rules cover the GORM models (another module's `infrastructure` can't be imported).
  The SQL rule reads string literals after `FROM`, `INTO`, `UPDATE`, `JOIN` and `TABLE` (upper
  case, as SQL is written here). It can't see SQL built from pieces, so it is a second net, not
  the main one. `REFERENCES` is not checked: `profiles.db` keeps its `ON DELETE CASCADE`
  foreign keys to `profiles` (the one documented exception).
- **Why a test and not `depguard` or `go-arch-lint`:** `golangci-lint` doesn't run in CI, and a
  plain Go test needs nothing installed, explains failures in our words and knows the "the list
  only shrinks" rule. It uses only the standard library.

## When the test fails

The message names the rule, the file and what to do, for example:

```
[cross-module] internal/modules/playback/application/start.go: internal/modules/playback/application
imports internal/modules/library/infrastructure/sqlite/models; from another module (or from outside)
only modules/library/contracts may be imported; its tables and models belong to library: ask it
through its contracts
```

Fix the code: add what you need to the other module's `contracts` (a method or an event), declare
a port in your `application/ports.go` and let `internal/host` pass an adapter. Don't add the
violation to the exceptions list.

## Inherited exceptions (`legacy_allowlist.txt`)

Code that already broke a rule when the test was added is listed in
[internal/archtest/legacy_allowlist.txt](../../internal/archtest/legacy_allowlist.txt), one
`<rule> <folder> <import>` per line, sorted. On the first version it had **26 entries**; since
S-06 it had **25**, since S-18b (b) **12**, since S-19 (a) **8**, and since S-19 (b) it has **7**:

- `core` (3 at first; none now): nothing outside `internal/host` imports `internal/core`
  (`internal/server` became `internal/host` in S-06, which may import it as the bridge;
  `internal/cron` takes its dependencies through an interface since S-19 (a), `mobile` builds and
  runs its server through `internal/host` since S-19 (a), and the last routes of
  `internal/handlers` moved into modules in S-19 (b), which read `core.App` through the adapter
  in `internal/host/legacyapp`; `internal/handlers` is gone);
- `gorm` (22 at first; 19 since offline mode was parked, S-16a; 9 since S-18b (b); 7 now):
  `internal/database/db` and the `internal/profiles` packages (`store`, `metadata`) use GORM or
  its SQLite driver (`internal/local` did until S-16a; `internal/plugin` until S-18b (b), when the
  plugins' storage table moved to the extensions module's `infrastructure/sqlite`;
  `internal/handlers` and `internal/database/db_bridge` imported GORM until S-19 (a), they ask
  `db.IsRecordNotFound` now; the handlers no longer use GORM at all, while `db_bridge`'s queries
  still go through `db.Gorm()` until a later S-19 step moves them into repositories).

**The list can only shrink:**

- when an entry no longer breaks its rule (the code was fixed or moved), the test fails until the
  line is deleted;
- on a pull request, `scripts/archtest-allowlist-check.sh` (CI step "Architecture exceptions only
  shrink") fails if the list has an entry the base branch doesn't have. A package that moves
  doesn't keep its exceptions: code that moves into the new layout follows the rules;
- `internal/modules`, `internal/shared` and `internal/host` can't be listed: they are born
  following the rules.

The refactor empties the list as legacy code moves into modules (PLAN step S-19).

```sh
bash scripts/archtest-allowlist-check.sh origin/main    # compare with the base branch locally
bash scripts/archtest-allowlist-check_test.sh           # the script's own tests
```

## Changing the rules or the table owners

- The rules are in `internal/archtest/rules.go`. Each rule has a case in `rules_test.go` that
  builds a small fake repository with one file that breaks it and checks the exact violations;
  `cleanTree` there follows every rule and must stay without violations. A new rule needs both.
- `table_owners.txt` is the table → owner map (`<database file> <table> <owner>`). When a module
  adds a table, add its line in the same pull request.
- `TestTableOwnersFollowParkingDecision` locks the maintainer's parking decision in that map:
  a feature that is not parked (`mediastream`, `directstream`, `nativeplayer`, `videocore`,
  `mkvparser`, `matroska`, `continuity`, `customsource`) never owns a table as `parked/<feature>`,
  and `mediastream_settings` belongs to `playback`. If the decision changes, change the test with
  it.
