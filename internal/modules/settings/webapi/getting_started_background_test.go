package webapi

import (
	"context"
	"seanime/internal/core"
	"seanime/internal/database/models"
	"seanime/internal/host/legacyapp"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// blockMediastreamSaves makes every save of the transcoding settings wait until release closes;
// entered closes when the first one starts.
func blockMediastreamSaves(t *testing.T, db *gorm.DB) (entered, release chan struct{}) {
	t.Helper()
	entered, release = make(chan struct{}), make(chan struct{})
	var once sync.Once
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:block-mediastream-save", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Model.(*models.MediastreamSettings); !ok {
			return
		}
		once.Do(func() { close(entered) })
		<-release
	}))
	t.Cleanup(func() { // a failed test doesn't leave the save blocked
		select {
		case <-release:
		default:
			close(release)
		}
	})
	return entered, release
}

// #325: the first setup turned on the streaming it chose (torrent streaming, transcoding, debrid)
// in bare goroutines that outlived the request, and stopping the server didn't wait for them: a
// shutdown right after the first setup could cut the save off. They now run through the app's
// tracked background work, which the server's cleanup waits for.
func TestFirstSetupStreamingSavesAreWaitedForWhenTheServerStops(t *testing.T) {
	logger := util.NewLogger()
	database := testutil.NewTestEnv(t).MustNewDatabase(logger)
	_, err := database.UpsertMediastreamSettings(&models.MediastreamSettings{
		BaseModel: models.BaseModel{ID: 1}, TranscodeEnabled: false, FfmpegPath: "/usr/bin/ffmpeg",
	})
	require.NoError(t, err)
	_, err = database.UpsertTorrentstreamSettings(&models.TorrentstreamSettings{BaseModel: models.BaseModel{ID: 1}})
	require.NoError(t, err)
	entered, release := blockMediastreamSaves(t, database.Handle().Gorm())
	app := &core.App{Logger: logger, Database: database}
	h := NewHandler(Deps{App: legacyapp.New(app)})

	h.saveGettingStartedStreamingChoices(false, true, "", "")
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the transcoding save never started")
	}

	// The save is still running: a stop that can't wait says so (it would return nil if the save
	// were a bare goroutine nobody tracks).
	gaveUp, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, app.ShutdownBackground(gaveUp), context.Canceled, "the save in flight is tracked")

	// A stop that waits returns once the save has landed.
	close(release)
	require.NoError(t, app.ShutdownBackground(context.Background()))
	got, found := database.GetMediastreamSettings()
	require.True(t, found)
	require.True(t, got.TranscodeEnabled, "the save landed before the stop returned")

	// While the server stops, a first setup still saves its choices: in the request itself.
	h.saveGettingStartedStreamingChoices(true, false, "", "")
	ts, found := database.GetTorrentstreamSettings()
	require.True(t, found)
	require.True(t, ts.Enabled, "the save ran in the request once the server was stopping")
}
