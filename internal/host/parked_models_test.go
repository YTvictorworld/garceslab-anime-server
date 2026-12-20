package host

import (
	"testing"

	"seanime/internal/database/db"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// The tables of the parked local library scanner (S-16b) stay in seanime.db: host passes their
// models to the app database, which migrates them with its own (the scanned files themselves,
// local_files, are still the app database's).
func TestParkedScannerTablesStay(t *testing.T) {
	logger := zerolog.Nop()
	database, err := db.NewDatabaseWithOptions(t.TempDir(), "seanime", &logger, db.Options{Schemas: db.Schemas(parkedDatabaseModels()...)})
	require.NoError(t, err)
	for _, table := range []string{"scan_summaries", "shelved_local_files", "local_files"} {
		require.True(t, database.Gorm().Migrator().HasTable(table), table)
	}
}
