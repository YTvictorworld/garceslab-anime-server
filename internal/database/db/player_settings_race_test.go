package db

import (
	"seanime/internal/database/models"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// forgetCachedPlayerSettings empties the transcoding and torrent streaming caches, as a restart of
// the server does, before and after the test.
// The transcoding settings are cached in each database's own store (S-15 (d)), empty at first.
func forgetCachedPlayerSettings(t *testing.T) {
	t.Helper()
	CurrTorrentstreamSettings = nil
	t.Cleanup(func() {
		CurrTorrentstreamSettings = nil
	})
}

// Regression test for #205: requests and the first setup save the transcoding and torrent
// streaming settings while the modules and other requests read them. The cache package variables
// were read and written without a lock: a data race (this test fails with go test -race on the
// code before #205).
func TestPlayerSettingsConcurrentReadsAndSaves(t *testing.T) {
	forgetCachedPlayerSettings(t)
	database := newSettingsTestDatabase(t)
	_, err := database.UpsertMediastreamSettings(&models.MediastreamSettings{BaseModel: models.BaseModel{ID: 1}, TranscodePreset: "fast"})
	require.NoError(t, err)
	_, err = database.UpsertTorrentstreamSettings(&models.TorrentstreamSettings{BaseModel: models.BaseModel{ID: 1}, StreamingServerPort: 43214})
	require.NoError(t, err)

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				ms, found := database.GetMediastreamSettings()
				if !found || ms.TranscodePreset != "fast" {
					t.Errorf("GetMediastreamSettings = %+v, %v", ms, found)
					return
				}
				ts, found := database.GetTorrentstreamSettings()
				if !found || ts.StreamingServerPort != 43214 {
					t.Errorf("GetTorrentstreamSettings = %+v, %v", ts, found)
					return
				}
			}
		}()
	}

	var writers sync.WaitGroup
	for w := 0; w < 2; w++ {
		writers.Add(1)
		go func(w int) {
			defer writers.Done()
			for i := 0; i < 25; i++ {
				on := (i+w)%2 == 0
				if _, err := database.UpsertMediastreamSettings(&models.MediastreamSettings{BaseModel: models.BaseModel{ID: 1}, TranscodePreset: "fast", TranscodeEnabled: on}); err != nil {
					t.Errorf("UpsertMediastreamSettings: %v", err)
					return
				}
				if _, err := database.UpsertTorrentstreamSettings(&models.TorrentstreamSettings{BaseModel: models.BaseModel{ID: 1}, StreamingServerPort: 43214, Enabled: on}); err != nil {
					t.Errorf("UpsertTorrentstreamSettings: %v", err)
					return
				}
			}
		}(w)
	}
	writers.Wait()
	close(stop)
	wg.Wait()
}

// The mediastream module caches the settings with its default executable paths filled in, without
// saving them (#205). It replaces the cached value only if it is still the one it read.
func TestReplaceCachedMediastreamSettings(t *testing.T) {
	forgetCachedPlayerSettings(t)
	database := newSettingsTestDatabase(t)

	saved, err := database.UpsertMediastreamSettings(&models.MediastreamSettings{BaseModel: models.BaseModel{ID: 1}, TranscodePreset: "fast"})
	require.NoError(t, err)

	withDefaults := &models.MediastreamSettings{BaseModel: models.BaseModel{ID: 1}, TranscodePreset: "fast", FfmpegPath: "ffmpeg", FfprobePath: "ffprobe"}
	database.ReplaceCachedMediastreamSettings(saved, withDefaults)
	got, found := database.GetMediastreamSettings()
	require.True(t, found)
	assert.Same(t, withDefaults, got, "the cache holds the new value")
	assert.Equal(t, "", saved.FfmpegPath, "the old value doesn't change")

	var row models.MediastreamSettings
	require.NoError(t, database.gormdb.Where("id = ?", 1).First(&row).Error)
	assert.Equal(t, "", row.FfmpegPath, "nothing is saved")

	// A value that is no longer cached (a newer save happened) doesn't replace the cache.
	newer, err := database.UpsertMediastreamSettings(&models.MediastreamSettings{BaseModel: models.BaseModel{ID: 1}, TranscodePreset: "slow"})
	require.NoError(t, err)
	database.ReplaceCachedMediastreamSettings(withDefaults, &models.MediastreamSettings{TranscodePreset: "stale"})
	got, _ = database.GetMediastreamSettings()
	assert.Same(t, newer, got)

	// Nothing cached (the value was read from the database): nothing is cached.
	database.MediastreamSettingsStore().Set(nil)
	read, found := database.GetMediastreamSettings()
	require.True(t, found)
	database.ReplaceCachedMediastreamSettings(read, withDefaults)
	assert.Nil(t, database.MediastreamSettingsStore().Get())
}
