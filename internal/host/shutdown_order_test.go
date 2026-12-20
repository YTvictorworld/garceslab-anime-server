package host

import (
	"seanime/internal/core"
	"testing"

	"github.com/stretchr/testify/require"
)

// #325: stopping the server (the cleanup before an update restart) closed profiles.db before the
// playback module's Close, which waits for the media core's last progress and watch history
// writes, all of them to profiles.db. Those writes failed with "database is closed" and the last
// progress was lost. The databases now close after every module's Close: a write the playback
// module makes while it closes lands in profiles.db.
func TestShutdownClosesProfilesDBAfterThePlaybackModuleFinishes(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	opts := appConfigOptions(core.SeanimeFlags{DataDir: dataDir}, nil)
	var app *core.App
	closed := false
	var lastWrite error
	saved := 0
	buildPlayback := opts.NewPlayback
	opts.NewPlayback = func(deps core.PlaybackDeps) *core.PlaybackParts {
		parts := buildPlayback(deps)
		closePlayback := parts.Close
		parts.Close = func() error {
			err := closePlayback()
			// Like the media core's last progress save, made while the module closes (TEST_ENV
			// keeps profiles.db in memory, so the write is read back here, before it closes).
			db := app.ProfilesParts.DB.Gorm()
			lastWrite = db.Exec("CREATE TABLE shutdown_probe (saved INTEGER)").Error
			if lastWrite == nil {
				lastWrite = db.Exec("INSERT INTO shutdown_probe VALUES (1)").Error
			}
			if lastWrite == nil {
				lastWrite = db.Raw("SELECT saved FROM shutdown_probe").Scan(&saved).Error
			}
			closed = true
			return err
		}
		return parts
	}
	app = core.NewApp(opts, nil)
	require.NotNil(t, app.PlaybackParts(), "core.NewApp built the playback module")
	require.NotNil(t, app.ProfilesParts, "core.NewApp opened profiles.db")
	profilesDB := app.ProfilesParts.DB

	app.Cleanup()

	require.True(t, closed, "the cleanup closed the playback module")
	require.NoError(t, lastWrite, "the playback module's last write must reach profiles.db")
	require.Equal(t, 1, saved, "the write is in profiles.db")
	require.Error(t, profilesDB.Gorm().Exec("SELECT 1").Error, "profiles.db is closed at the end of the cleanup")
}
