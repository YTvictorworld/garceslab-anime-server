package host

import (
	"seanime/internal/host/seanimedb"
	"seanime/internal/testutil"
)

// The app database of this package's tests that open it through internal/testutil.
func init() { testutil.UseDatabaseOpener(seanimedb.OpenForTests) }
