// Package sqlitex opens a SQLite database file for the code that owns it. It is technical code
// with no business rules (PLAN §4.7 bis, decision of 2026-12-17): it only builds the connection
// string, opens the file through GORM and the pure-Go glebarez/modernc driver, sizes the
// connection pool and checks that the options it asked for are really on. The tables, the
// migrations and the queries belong to the module that owns the file.
//
// # Rules
//
//   - Every option goes in the driver's `_pragma=name(value)` form. The mattn-style options
//     used elsewhere in Seanime (`_foreign_keys=on`, `_journal_mode=WAL`) are silently ignored
//     by this driver (#177).
//   - Files are always opened in WAL mode (journal_mode(WAL)): readers don't block the writer.
//   - A DB is not a global: internal/host opens it and passes it to the modules that use the file
//     (constructor injection, as with the catalog module's cache).
//   - ":memory:" opens a private in-memory database with a single connection (every connection to
//     ":memory:" is a different database); it is meant for tests.
package sqlitex
