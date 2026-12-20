// Package testenv builds the profiles module's pieces on a test profiles.db, for the tests of
// this module, of the modules that use profiles (library) and of the legacy handlers. Only test
// files import it.
package testenv

import (
	"testing"

	"seanime/internal/modules/profiles/application/avatars"
	"seanime/internal/modules/profiles/infrastructure/settings"
	"seanime/internal/modules/profiles/infrastructure/sqlite"
	"seanime/internal/modules/profiles/infrastructure/store"
	"seanime/internal/shared/sqlitex"
)

// Env is a test profiles.db with the profile service and the settings store on it.
type Env struct {
	Store    *store.Store
	DB       *sqlitex.DB
	Service  *sqlite.Service
	Settings *settings.Store
}

// Open opens profiles.db in dir ("" for an in-memory one) with the profiles module's tables only
// (the library's and the catalog's are theirs; refactor step S-19 (c)), and builds the
// profile service (with opts; the avatar catalog is filled in) and the settings store on it. Both
// are closed when the test ends.
func Open(t testing.TB, dir string, opts sqlite.Options) *Env {
	t.Helper()
	st, err := store.Open(dir, store.OtherTables{})
	if err != nil {
		t.Fatalf("testenv: open profiles.db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if opts.Avatars == nil {
		opts.Avatars = avatars.MustLoad()
	}
	svc, err := sqlite.New(st.Handle(), opts)
	if err != nil {
		t.Fatalf("testenv: profile service: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	return &Env{Store: st, DB: st.Handle(), Service: svc, Settings: settings.NewStore(st.Handle())}
}

// Avatar is an avatar id of the bundled catalog.
const Avatar = "gl-lorelei-01"
