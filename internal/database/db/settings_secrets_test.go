package db_test

import (
	"seanime/internal/database/models"
	"seanime/internal/host/seanimedb"
	"seanime/internal/util"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Not real passwords or keys.
const (
	fakeDBVlcPassword    = "fake-vlc-password-288-db"
	fakeDBTranslateKey   = "fake-translate-key-288-db"
	fakeDBQbitPassword   = "fake-qbit-password-288-db"
	fakeDBTransmission   = "fake-transmission-password-288-db"
	fakeDBNakamaHost     = "fake-nakama-host-288-db"
	fakeDBNakamaRemote   = "fake-nakama-remote-288-db"
	fakeDBNewQbitPasswrd = "fake-qbit-password-288-db-new"
)

func settingsWithSecrets() *models.Settings {
	s := savedSettings()
	s.MediaPlayer.VlcPassword = fakeDBVlcPassword
	s.MediaPlayer.VcTranslateApiKey = fakeDBTranslateKey
	s.Torrent.QBittorrentPassword = fakeDBQbitPassword
	s.Torrent.TransmissionPassword = fakeDBTransmission
	s.Nakama = &models.NakamaSettings{HostPassword: fakeDBNakamaHost, RemoteServerPassword: fakeDBNakamaRemote}
	return s
}

func secretsOf(s *models.Settings) [6]string {
	return [6]string{
		s.GetMediaPlayer().VlcPassword, s.GetMediaPlayer().VcTranslateApiKey,
		s.GetTorrent().QBittorrentPassword, s.GetTorrent().TransmissionPassword,
		s.GetNakama().HostPassword, s.GetNakama().RemoteServerPassword,
	}
}

var allFakeDBSecrets = [6]string{fakeDBVlcPassword, fakeDBTranslateKey, fakeDBQbitPassword, fakeDBTransmission, fakeDBNakamaHost, fakeDBNakamaRemote}

// #288: clients and plugins never get the settings' secrets, so every save they make has them
// empty. Such a save keeps the stored secrets, in the cache and in the database (after a restart),
// whoever calls UpsertSettings; a new value replaces one, a clear flag removes it.
func TestUpsertSettingsKeepsStoredSecretsOnEmptySave(t *testing.T) {
	dir := t.TempDir()
	database, err := seanimedb.OpenForTests(dir, "secrets_test", util.NewLogger())
	require.NoError(t, err)

	_, err = database.UpsertSettings(settingsWithSecrets())
	require.NoError(t, err)

	// A client's save: the same settings with every secret empty, and a change.
	next := savedSettings()
	next.Library.AutoPlayNextEpisode = false
	next.Nakama = &models.NakamaSettings{Username: "me"}
	saved, err := database.UpsertSettings(next)
	require.NoError(t, err)
	assert.Equal(t, allFakeDBSecrets, secretsOf(saved), "the saved value lost the secrets")
	assert.False(t, saved.Library.AutoPlayNextEpisode, "the change was saved")
	assert.True(t, saved.MediaPlayer.VlcPasswordConfigured)

	// The Nakama helper replaces the whole section.
	_, err = database.UpsertNakamaSettings(&models.NakamaSettings{Username: "other"})
	require.NoError(t, err)

	// After a restart (a new connection, an empty cache) the database still holds them.
	sqlDB, err := database.Handle().Gorm().DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
	reopened, err := seanimedb.OpenForTests(dir, "secrets_test", util.NewLogger())
	require.NoError(t, err)
	t.Cleanup(func() {
		if sqlDB, err := reopened.Handle().Gorm().DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	got, err := reopened.GetSettings()
	require.NoError(t, err)
	assert.Equal(t, allFakeDBSecrets, secretsOf(got), "the database lost the secrets")
	assert.Equal(t, "other", got.GetNakama().Username)

	// A new value replaces one; the others stay.
	next = savedSettings()
	next.Torrent.QBittorrentPassword = fakeDBNewQbitPasswrd
	_, err = reopened.UpsertSettings(next)
	require.NoError(t, err)
	want := allFakeDBSecrets
	want[2] = fakeDBNewQbitPasswrd
	got, _ = reopened.GetSettings()
	assert.Equal(t, want, secretsOf(got))

	// The clear flags remove them.
	next = savedSettings()
	next.MediaPlayer.ClearVlcPassword = true
	next.MediaPlayer.ClearVcTranslateApiKey = true
	next.Torrent.ClearQBittorrentPassword = true
	next.Torrent.ClearTransmissionPassword = true
	next.Nakama = &models.NakamaSettings{ClearHostPassword: true, ClearRemoteServerPassword: true}
	saved, err = reopened.UpsertSettings(next)
	require.NoError(t, err)
	assert.Equal(t, [6]string{}, secretsOf(saved))
	assert.False(t, saved.MediaPlayer.ClearVlcPassword, "the clear flag is not kept")
	assert.False(t, saved.MediaPlayer.VlcPasswordConfigured)
	forgetCachedSettings(t, reopened)
	got, _ = reopened.GetSettings()
	assert.Equal(t, [6]string{}, secretsOf(got), "the database still holds a removed secret")
}

// #288: a save that reuses the cached sections (a shallow copy of GetSettings' value, as the
// auto-downloader route does) never writes to them while other goroutines read them. Fails with
// go test -race if UpsertSettings writes the cached sections.
func TestUpsertSettingsNeverWritesTheCachedSections(t *testing.T) {
	database := newSettingsTestDatabase(t)
	_, err := database.UpsertSettings(settingsWithSecrets())
	require.NoError(t, err)
	forgetCachedSettings(t, database) // read back from the database: no ...Configured flag set

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				s, _ := database.GetSettings()
				if s != nil && s.MediaPlayer != nil {
					_ = s.MediaPlayer.VlcPasswordConfigured
					_ = s.Torrent.ClearQBittorrentPassword
					_ = s.Nakama.HostPasswordConfigured
				}
			}
		}()
	}
	for i := 0; i < 20; i++ {
		curr, err := database.GetSettings()
		require.NoError(t, err)
		next := *curr
		next.AutoDownloader = &models.AutoDownloaderSettings{Interval: 15 + i}
		_, err = database.UpsertSettings(&next)
		require.NoError(t, err)
	}
	close(stop)
	wg.Wait()

	got, _ := database.GetSettings()
	assert.Equal(t, allFakeDBSecrets, secretsOf(got))
}
