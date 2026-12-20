package db

import (
	"seanime/internal/database/models"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Regression test for #331: GetSettings returned the cached value itself, the one the app keeps
// as the settings in use (core.App.Settings) and every other reader holds, so a caller that
// changed what it got changed the settings for everyone, while they read them. With -race this
// test reported the reader goroutines reading the fields the caller was writing.
func TestGetSettingsReturnsAValueTheCallerOwns(t *testing.T) {
	database := newSettingsTestDatabase(t)
	in := savedSettings()
	in.Library.LibraryPaths = []string{"/more-anime"}
	in.Manga = &models.MangaSettings{LocalSourceDirectory: "/manga"}
	in.Nakama = &models.NakamaSettings{Username: "me", HostUnsharedAnimeIds: models.IntSlice{1, 2}}
	in.ListSync = &models.ListSyncSettings{}
	in.AutoDownloader = &models.AutoDownloaderSettings{Interval: 20}
	in.Discord = &models.DiscordSettings{}
	in.Notifications = &models.NotificationSettings{}
	_, err := database.UpsertSettings(in)
	require.NoError(t, err)

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 4 {
		wg.Add(1)
		go func() { // other readers of the settings
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				s, _ := database.GetSettings()
				_ = s.Library.LibraryPath
				_ = s.Library.LibraryPaths[0]
				_ = s.Torrent.QBittorrentHost
				_ = s.Manga.LocalSourceDirectory
				_ = s.Nakama.HostUnsharedAnimeIds[0]
				_ = s.AutoDownloader.Interval
			}
		}()
	}
	for i := range 30 { // a caller that changes what GetSettings gave it
		s, err := database.GetSettings()
		require.NoError(t, err)
		s.Library.LibraryPath = "/changed"
		s.Library.LibraryPaths[0] = "/changed"
		s.Torrent.QBittorrentHost = "changed"
		s.Manga.LocalSourceDirectory = "/changed"
		s.Nakama.HostUnsharedAnimeIds[0] = 100 + i
		s.AutoDownloader.Interval = 100 + i
		s.MediaPlayer.Host = "changed"
		s.Anilist.HideAudienceScore = false
	}
	close(stop)
	wg.Wait()

	got, err := database.GetSettings()
	require.NoError(t, err)
	assert.Equal(t, "/anime", got.Library.LibraryPath)
	assert.Equal(t, []string{"/more-anime"}, []string(got.Library.LibraryPaths))
	assert.Equal(t, "192.0.2.10", got.Torrent.QBittorrentHost)
	assert.Equal(t, "/manga", got.Manga.LocalSourceDirectory)
	assert.Equal(t, models.IntSlice{1, 2}, got.Nakama.HostUnsharedAnimeIds)
	assert.Equal(t, 20, got.AutoDownloader.Interval)
	assert.Equal(t, "127.0.0.1", got.MediaPlayer.Host)
	assert.True(t, got.Anilist.HideAudienceScore)
}

// Regression test for #331: the value passed to UpsertSettings stays the caller's: changing it
// after the save doesn't change what GetSettings answers.
func TestUpsertSettingsKeepsItsOwnCopy(t *testing.T) {
	database := newSettingsTestDatabase(t)
	in := savedSettings()
	_, err := database.UpsertSettings(in)
	require.NoError(t, err)

	in.Library.LibraryPath = "/changed"
	in.Torrent.QBittorrentHost = "changed"

	got, err := database.GetSettings()
	require.NoError(t, err)
	assert.Equal(t, "/anime", got.Library.LibraryPath)
	assert.Equal(t, "192.0.2.10", got.Torrent.QBittorrentHost)
}

// Review of #331: gorm saves a zero field whose column has a default (Discord's
// RichPresenceUseMediaTitleStatus) with that default and sets it in the row it wrote. The value
// UpsertSettings returns and the cache show what was saved, as before #331, when the row shared
// that section with them; the copies added by #331 had lost it.
func TestUpsertSettingsKeepsTheColumnDefaultsItSaved(t *testing.T) {
	database := newSettingsTestDatabase(t)
	in := savedSettings()
	in.Discord = &models.DiscordSettings{RichPresenceUseMediaTitleStatus: false}
	out, err := database.UpsertSettings(in)
	require.NoError(t, err)
	assert.True(t, out.Discord.RichPresenceUseMediaTitleStatus, "the returned value")

	got, err := database.GetSettings()
	require.NoError(t, err)
	assert.True(t, got.Discord.RichPresenceUseMediaTitleStatus, "the cache")

	forgetCachedSettings(t, database)
	loaded, err := database.GetSettings()
	require.NoError(t, err)
	assert.True(t, loaded.Discord.RichPresenceUseMediaTitleStatus, "the database row")
	assert.NotSame(t, out.Discord, got.Discord, "the caller and the cache don't share the section")
}
