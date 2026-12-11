// Package archtest is the architecture test: it reads the imports and some of the code of every
// Go package in the repository and fails when a module rule is broken (see docs/architecture/archtest.md).
//
// The rules are about where code lives:
//
//	internal/modules/<m>/{module.go, contracts/, domain/, application/, infrastructure/, webapi/}
//	internal/host     the composition root, the only one that wires modules
//	internal/shared   technical code shared by everyone, without business rules
//	internal/parked   parked features: switched-off skeletons that only internal/host wires
//
// Code that already broke a rule when the test was added is listed in legacy_allowlist.txt.
// That list can only shrink: a stale entry fails the test, and scripts/archtest-allowlist-check.sh
// fails a pull request that adds an entry.
//
// The test reads the source files directly (go/parser) instead of asking the go tool for the
// package graph, so it sees every file whatever its build tags (OS-specific files, for
// example) and needs nothing outside the standard library. Test files (*_test.go) are not checked
// against the import rules: tests may use testify, fakes or other helpers.
package archtest
