package anilist_platform_test

import (
	"seanime/internal/host/seanimedb"
	"seanime/internal/testutil"
)

// The app database of this package's tests (testutil.UseDatabaseOpener).
func init() { testutil.UseDatabaseOpener(seanimedb.OpenForTests) }
