package db_test

import (
	"seanime/internal/database/models"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Review of #288: the auto-downloader and media-player routes and UpsertNakamaSettings save a
// shallow copy of the cached settings, so its sections are the ones every reader holds.
// UpsertSettings cleaned the torrent hosts and paths and resolved the library paths in those
// sections, writing fields that readers were reading. Fails with go test -race if UpsertSettings
// writes a section it shares with the cached settings.
func TestUpsertSettingsNeverWritesSectionsSharedWithTheCache(t *testing.T) {
	database := newSettingsTestDatabase(t)
	first := settingsWithSecrets()
	first.Library.LibraryPaths = []string{"/more-anime"}
	first.Manga = &models.MangaSettings{LocalSourceDirectory: "/manga"}
	_, err := database.UpsertSettings(first)
	require.NoError(t, err)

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
				_ = s.Torrent.QBittorrentHost
				_ = s.Torrent.TransmissionHost
				_ = s.Torrent.QBittorrentPath
				_ = s.Torrent.TransmissionPath
				_ = s.Library.LibraryPath
				for _, p := range s.Library.LibraryPaths {
					_ = p
				}
				_ = s.Manga.LocalSourceDirectory
				_ = s.MediaPlayer.VlcPassword
				_ = s.Nakama.HostPassword
			}
		}()
	}
	for i := 0; i < 30; i++ {
		curr, err := database.GetSettings()
		require.NoError(t, err)
		next := *curr // as the auto-downloader route does
		next.AutoDownloader = &models.AutoDownloaderSettings{Interval: 15 + i}
		_, err = database.UpsertSettings(&next)
		require.NoError(t, err)
		if i%10 == 0 {
			_, err = database.UpsertNakamaSettings(&models.NakamaSettings{Username: "me"})
			require.NoError(t, err)
		}
	}
	close(stop)
	wg.Wait()

	got, _ := database.GetSettings()
	assert.Equal(t, allFakeDBSecrets, secretsOf(got))
	assert.Equal(t, "192.0.2.10", got.Torrent.QBittorrentHost)
}
