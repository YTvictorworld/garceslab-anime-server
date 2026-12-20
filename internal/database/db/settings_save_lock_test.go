package db_test

import (
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pauseFirstSaveAfterMerge makes the first save that reaches hook stop right after it merged the
// stored secrets into what it saves, until release is closed. paused is closed when it stops.
func pauseFirstSaveAfterMerge(t *testing.T, hook *func()) (paused, release chan struct{}) {
	t.Helper()
	paused, release = make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	*hook = func() {
		// Not sync.Once: its other callers would wait for the first one, serialising the saves.
		if first.CompareAndSwap(false, true) {
			close(paused)
			<-release
		}
	}
	t.Cleanup(func() { *hook = nil })
	return paused, release
}

// runConcurrently starts the paused save, then the second one; the second gets 300 ms to finish
// while the first is held (it can only if nothing serialises the saves), then both finish.
func runConcurrently(t *testing.T, paused, release chan struct{}, first, second func()) {
	t.Helper()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); first() }()
	select {
	case <-paused:
	case <-time.After(5 * time.Second):
		t.Fatal("the first save never reached the merge")
	}
	done := make(chan struct{})
	go func() { defer close(done); second() }()
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	wg.Wait()
	<-done
}

// Review of #288: UpsertSettings read the stored settings, merged the secrets and wrote without a
// lock. A save with an empty password (it keeps the stored one) that read the settings before a
// "remove password" save, and wrote after it, brought the removed password back.
func TestConcurrentClearAndEmptySaveNeverBringBackAPassword(t *testing.T) {
	database := newSettingsTestDatabase(t)
	_, err := database.UpsertSettings(settingsWithSecrets())
	require.NoError(t, err)

	paused, release := pauseFirstSaveAfterMerge(t, db.TestHookSettingsMerged)
	runConcurrently(t, paused, release,
		func() { _, err := database.UpsertSettings(savedSettings()); assert.NoError(t, err) }, // the empty save
		func() {
			s := savedSettings()
			s.Torrent.ClearQBittorrentPassword = true
			_, err := database.UpsertSettings(s)
			assert.NoError(t, err)
		})

	forgetCachedSettings(t, database)
	got, err := database.GetSettings()
	require.NoError(t, err)
	assert.Empty(t, got.Torrent.QBittorrentPassword, "a removed password came back")
	assert.Equal(t, fakeDBTransmission, got.Torrent.TransmissionPassword)
}

// The same for UpsertNakamaSettings, which reads the settings and saves a changed copy.
func TestConcurrentNakamaSaveNeverBringsBackAPassword(t *testing.T) {
	database := newSettingsTestDatabase(t)
	_, err := database.UpsertSettings(settingsWithSecrets())
	require.NoError(t, err)

	paused, release := pauseFirstSaveAfterMerge(t, db.TestHookSettingsMerged)
	runConcurrently(t, paused, release,
		func() {
			_, err := database.UpsertNakamaSettings(&models.NakamaSettings{Username: "me"})
			assert.NoError(t, err)
		},
		func() {
			s := savedSettings()
			s.Nakama = &models.NakamaSettings{ClearHostPassword: true}
			_, err := database.UpsertSettings(s)
			assert.NoError(t, err)
		})

	forgetCachedSettings(t, database)
	got, err := database.GetSettings()
	require.NoError(t, err)
	assert.Empty(t, got.GetNakama().HostPassword, "a removed passcode came back")
}

// The same for the debrid API key: a save without the key (it keeps the stored one) racing a
// "remove key" save.
func TestConcurrentDebridClearAndEmptySaveNeverBringBackTheKey(t *testing.T) {
	database := newSettingsTestDatabase(t)
	const fakeKey = "fake-debrid-key-288-db"
	_, err := database.SaveDebridSettingsKeepingKey(&models.DebridSettings{BaseModel: models.BaseModel{ID: 1}, Provider: "torbox", ApiKey: fakeKey})
	require.NoError(t, err)

	paused, release := pauseFirstSaveAfterMerge(t, db.TestHookDebridMerged)
	runConcurrently(t, paused, release,
		func() {
			_, err := database.SaveDebridSettingsKeepingKey(&models.DebridSettings{BaseModel: models.BaseModel{ID: 1}, Provider: "torbox"})
			assert.NoError(t, err)
		},
		func() {
			_, err := database.SaveDebridSettingsKeepingKey(&models.DebridSettings{BaseModel: models.BaseModel{ID: 1}, Provider: "torbox", ClearApiKey: true})
			assert.NoError(t, err)
		})

	database.DebridSettingsStore().Set(nil)
	got, found := database.GetDebridSettings()
	require.True(t, found)
	assert.Empty(t, got.ApiKey, "a removed key came back")
}
