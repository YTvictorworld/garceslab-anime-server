package handlers

import (
	"seanime/internal/database/models"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The first setup (HandleGettingStarted) turns on transcoding and torrent streaming, when chosen,
// in goroutines while the modules refresh (and any other request) reads the same settings. It used
// to change the cached settings value in place, which every reader shares: a data race (#205).
// It now saves a changed copy. These tests fail with go test -race on the old code, and the
// "value a reader already holds" checks fail on the old code even without -race.

// readWhile calls read in 4 goroutines, again and again, until run returns. Every goroutine reads
// once before run starts, so the race detector sees the reads (they would otherwise be able to
// start only after run).
func readWhile(read func() bool, run func()) {
	var wg, started sync.WaitGroup
	stop := make(chan struct{})
	for r := 0; r < 4; r++ {
		wg.Add(1)
		started.Add(1)
		go func() {
			defer wg.Done()
			first := true
			for {
				select {
				case <-stop:
					return
				default:
				}
				ok := read()
				if first {
					first = false
					started.Done() // every reader has read once before run starts
				}
				if !ok {
					return
				}
			}
		}()
	}
	started.Wait()
	run()
	close(stop)
	wg.Wait()
}

func TestEnableTranscodingFromGettingStartedDoesNotChangeTheSharedSettings(t *testing.T) {
	logger := util.NewLogger()
	database := testutil.NewTestEnv(t).MustNewDatabase(logger)
	_, err := database.UpsertMediastreamSettings(&models.MediastreamSettings{
		BaseModel:        models.BaseModel{ID: 1},
		TranscodeEnabled: false,
		TranscodeHwAccel: "cpu",
		TranscodePreset:  "fast",
		FfmpegPath:       "/usr/bin/ffmpeg",
	})
	require.NoError(t, err)

	held, found := database.GetMediastreamSettings()
	require.True(t, found)

	readWhile(func() bool {
		s, found := database.GetMediastreamSettings()
		if !found || s.TranscodePreset != "fast" {
			t.Errorf("GetMediastreamSettings = %+v, %v", s, found)
			return false
		}
		_ = s.TranscodeEnabled && s.FfmpegPath != ""
		return true
	}, func() {
		enableTranscodingFromGettingStarted(database)
	})

	assert.False(t, held.TranscodeEnabled, "a value a reader already got must not change")

	got, found := database.GetMediastreamSettings()
	require.True(t, found)
	assert.True(t, got.TranscodeEnabled)
	assert.Equal(t, "cpu", got.TranscodeHwAccel, "the other fields are kept")
	assert.Equal(t, "fast", got.TranscodePreset, "the other fields are kept")
	assert.Equal(t, "/usr/bin/ffmpeg", got.FfmpegPath, "the other fields are kept")
	assert.Equal(t, uint(1), got.ID)
}

func TestEnableTorrentStreamingFromGettingStartedDoesNotChangeTheSharedSettings(t *testing.T) {
	logger := util.NewLogger()
	database := testutil.NewTestEnv(t).MustNewDatabase(logger)
	_, err := database.UpsertTorrentstreamSettings(&models.TorrentstreamSettings{
		BaseModel:           models.BaseModel{ID: 1},
		Enabled:             false,
		IncludeInLibrary:    false,
		AutoSelect:          true,
		TorrentClientPort:   43213,
		StreamingServerPort: 43214,
		StreamingServerHost: "0.0.0.0",
	})
	require.NoError(t, err)

	held, found := database.GetTorrentstreamSettings()
	require.True(t, found)

	readWhile(func() bool {
		s, found := database.GetTorrentstreamSettings()
		if !found || s.StreamingServerPort != 43214 {
			t.Errorf("GetTorrentstreamSettings = %+v, %v", s, found)
			return false
		}
		_ = s.Enabled && s.IncludeInLibrary
		return true
	}, func() {
		enableTorrentStreamingFromGettingStarted(database)
	})

	assert.False(t, held.Enabled, "a value a reader already got must not change")
	assert.False(t, held.IncludeInLibrary, "a value a reader already got must not change")

	got, found := database.GetTorrentstreamSettings()
	require.True(t, found)
	assert.True(t, got.Enabled)
	assert.True(t, got.IncludeInLibrary)
	assert.True(t, got.AutoSelect, "the other fields are kept")
	assert.Equal(t, 43213, got.TorrentClientPort, "the other fields are kept")
	assert.Equal(t, "0.0.0.0", got.StreamingServerHost, "the other fields are kept")
	assert.Equal(t, uint(1), got.ID)
}
