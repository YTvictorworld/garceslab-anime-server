# Table owners confirmed, test coverage baseline (#105)

Date: 2026-12
Files: `internal/archtest/table_owners.txt`, `internal/archtest/archtest_test.go`, `docs/architecture/coverage-baseline.md`, `docs/architecture/overview.md`, `docs/architecture/archtest.md`, `docs/README.md`

## 2026-12 (refactor step S-03, #105)

- **Table owners confirmed** (`internal/archtest/table_owners.txt`): the table → owner map of
  the architecture test is checked against the maintainer's parking decision. The settings of the
  transcoder (`mediastream_settings`) now belong to `playback` instead of a parked feature,
  because the transcoder is not parked. Every other line already matched the decision. A new test,
  `TestTableOwnersFollowParkingDecision` in `internal/archtest/archtest_test.go`, locks it: a
  feature that isn't parked never owns a table as `parked/<feature>`, and the SQL rule, with the
  real map, lets `playback` name `mediastream_settings`. Seanime has no such map. See
  [docs/architecture/archtest.md](../../docs/architecture/archtest.md).
- **Test coverage baseline** ([docs/architecture/coverage-baseline.md](../../docs/architecture/coverage-baseline.md)):
  the coverage of every package under `internal/`, measured the way CI runs the tests, before the
  refactor moves code into modules. It is a reference picture only: CI has no coverage threshold
  or check. Linked from [docs/architecture/overview.md](../../docs/architecture/overview.md).
