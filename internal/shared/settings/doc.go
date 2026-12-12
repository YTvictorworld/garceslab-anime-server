// Package settings keeps the current value of a group of settings for the whole server: a Store
// that internal/host creates at startup and passes to the code that reads or saves them. It
// replaces the package variables that used to cache them (db.CurrSettings for the app settings,
// and local.CurrSettings for the offline mode until it was parked), which were read and written
// without a lock.
//
// # Rules
//
//   - A value is a snapshot. Whoever saves builds the new value apart and calls Set with it; a
//     reader that called Get keeps the value it got, whole, even if a save happens meanwhile.
//     Get and Set never race (the value is behind an atomic.Pointer).
//   - Don't change a value after Set, nor a value you got from Get: every reader shares it.
//     (Legacy code still does it in a few places, see the characterization tests in
//     internal/database/db; that is a race the store can't prevent.)
//   - nil means "nothing cached": the owner reads the database and calls Set.
//   - A Store is not a global: each one is created by internal/host (or by a test) and passed in.
//
// The store knows nothing about what the settings mean (no business rules): the module that owns
// a group of settings validates and saves it, and each module reads its own section through a
// small interface (PLAN §4.7 bis).
package settings
