package playback

import (
	"context"
	"path/filepath"
	"testing"

	"seanime/internal/shared/sqlitex"

	"github.com/stretchr/testify/require"
)

// A seanime.db that ran the playback module's version 3 (the OCR tracks as first released, without
// failures and retry_after) gets those columns from version 4, its rows kept.
func TestPlaybackMigration4AddsTheOCRRetryColumns(t *testing.T) {
	handle, err := sqlitex.Open(filepath.Join(t.TempDir(), "seanime.db"), sqlitex.Options{})
	require.NoError(t, err)
	defer handle.Close()
	db := handle.Gorm()
	// The ocr_tracks table and the versions as version 3 left them.
	require.NoError(t, db.Exec(`CREATE TABLE ocr_tracks (id integer PRIMARY KEY AUTOINCREMENT, file_key text, track integer,
		provider text, info_hash text, file_id text, lang text, state text, kept integer, dropped integer, skipped integer,
		bytes integer, error text, updated_at datetime, last_access datetime)`).Error)
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX idx_ocr_tracks_file_track ON ocr_tracks(file_key, track)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO ocr_tracks (file_key, track, state) VALUES ('k', 3, 'ready')`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE schema_versions (module TEXT NOT NULL, version INTEGER NOT NULL, name TEXT NOT NULL,
		applied_at INTEGER NOT NULL, PRIMARY KEY (module, version))`).Error)
	for v := 1; v <= 3; v++ {
		require.NoError(t, db.Exec(`INSERT INTO schema_versions VALUES ('playback', ?, 'before', 0)`, v).Error)
	}
	require.False(t, db.Migrator().HasColumn("ocr_tracks", "failures"))

	var playback sqlitex.OwnedModels
	for _, o := range SeanimeDBTables() {
		if o.Owner == "playback" {
			playback = o
		}
	}
	require.NoError(t, sqlitex.Migrate(context.Background(), db, sqlitex.ModuleSchema{Module: "playback",
		Migrations: append([]sqlitex.Migration{{Version: 1, Name: "snapshot", Apply: sqlitex.AutoMigrate(playback.Models...)}}, playback.Later...)}))

	require.True(t, db.Migrator().HasColumn("ocr_tracks", "failures"))
	require.True(t, db.Migrator().HasColumn("ocr_tracks", "retry_after"))
	v, err := sqlitex.ModuleVersion(db, "playback")
	require.NoError(t, err)
	require.Equal(t, 4, v)
	var n int64
	require.NoError(t, db.Table("ocr_tracks").Where("file_key = 'k' AND state = 'ready'").Count(&n).Error)
	require.EqualValues(t, 1, n, "the row is kept")
}
