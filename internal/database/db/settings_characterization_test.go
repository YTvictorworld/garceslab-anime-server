package db_test

import (
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/host/seanimedb"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Characterization tests of the app settings cache (refactor step S-07, PLAN §8.6): they lock
// what GetSettings and UpsertSettings do today, right or wrong, so that replacing the cache keeps
// it. They are not a specification: when one of them has to change, the behaviour changed.

// newSettingsTestDatabase opens an empty database in a temporary folder, with its own empty
// settings cache.
func newSettingsTestDatabase(t *testing.T) *db.Database {
	t.Helper()
	database, err := seanimedb.OpenForTests(t.TempDir(), "settings_test", util.NewLogger())
	require.NoError(t, err)
	return database
}

// forgetCachedSettings empties the settings cache, as a restart of the server does: the next
// GetSettings reads the database.
func forgetCachedSettings(t *testing.T, database *db.Database) {
	t.Helper()
	database.SettingsStore().Set(nil)
}

// cachedSettings is what the cache holds now.
func cachedSettings(t *testing.T, database *db.Database) *models.Settings {
	t.Helper()
	return database.SettingsStore().Get()
}

func countSettingsRows(t *testing.T, database *db.Database) int64 {
	t.Helper()
	var n int64
	require.NoError(t, database.Handle().Gorm().Model(&models.Settings{}).Count(&n).Error)
	return n
}

func savedSettings() *models.Settings {
	return &models.Settings{
		BaseModel: models.BaseModel{ID: 1},
		Library: &models.LibrarySettings{
			LibraryPath:         "/anime",
			AutoPlayNextEpisode: true,
			TorrentProvider:     "none",
		},
		MediaPlayer: &models.MediaPlayerSettings{Default: "mpv", Host: "127.0.0.1"},
		Torrent:     &models.TorrentSettings{Default: "qbittorrent", QBittorrentHost: `" 192.0.2.10 "`},
		Anilist:     &models.AnilistSettings{HideAudienceScore: true},
	}
}

// With nothing saved (a new installation), GetSettings doesn't fail: it returns empty settings
// (ID 0, every section nil), keeps them in the cache and writes nothing to the database.
func TestSettingsCharacterizationEmptyDatabase(t *testing.T) {
	database := newSettingsTestDatabase(t)
	require.Nil(t, cachedSettings(t, database), "a new database starts with an empty cache")

	first, err := database.GetSettings()
	require.NoError(t, err)
	require.NotNil(t, first)
	assert.Equal(t, uint(0), first.ID)
	assert.Nil(t, first.Library)
	assert.Nil(t, first.MediaPlayer)
	assert.Nil(t, first.Torrent)
	assert.Nil(t, first.AutoDownloader)
	require.NotNil(t, cachedSettings(t, database), "the empty settings are cached")
	assert.Equal(t, first, cachedSettings(t, database))
	assert.NotSame(t, first, cachedSettings(t, database), "the caller gets a copy (#331)")

	second, err := database.GetSettings()
	require.NoError(t, err)
	assert.Equal(t, first, second, "the second call answers from the cache")
	assert.NotSame(t, first, second, "each call gets its own copy (#331)")
	assert.Equal(t, int64(0), countSettingsRows(t, database), "reading creates no row")

	paths, err := database.GetAllLibraryPathsFromSettings()
	require.NoError(t, err)
	assert.Empty(t, paths)
}

// After a save, the torrent client hosts and paths are cleaned in the caller's value, which
// UpsertSettings returns; the cache and the database row get copies of it (#331: the cache held
// the caller's own value).
func TestSettingsCharacterizationUpsertCachesTheCallersValue(t *testing.T) {
	database := newSettingsTestDatabase(t)

	in := savedSettings()
	out, err := database.UpsertSettings(in)
	require.NoError(t, err)
	assert.Same(t, in, out)
	assert.Equal(t, in, cachedSettings(t, database))
	assert.NotSame(t, in, cachedSettings(t, database), "the cache keeps its own copy (#331)")
	assert.Equal(t, "192.0.2.10", in.Torrent.QBittorrentHost, "quotes and spaces trimmed in the caller's value")
	assert.Nil(t, in.Library.LibraryPaths, "the caller's nil LibraryPaths stays nil")

	got, err := database.GetSettings()
	require.NoError(t, err)
	assert.Equal(t, in, got, "readers get the saved value from the cache")
	assert.NotSame(t, in, got, "as a copy (#331)")
	assert.Equal(t, int64(1), countSettingsRows(t, database))
}

// Saving after the empty settings were cached replaces them for every later reader.
func TestSettingsCharacterizationSaveReplacesTheEmptySettings(t *testing.T) {
	database := newSettingsTestDatabase(t)

	empty, err := database.GetSettings()
	require.NoError(t, err)
	require.Equal(t, uint(0), empty.ID)

	in := savedSettings()
	_, err = database.UpsertSettings(in)
	require.NoError(t, err)

	got, err := database.GetSettings()
	require.NoError(t, err)
	assert.Equal(t, in, got)
	assert.Equal(t, uint(0), empty.ID, "the value a reader already holds doesn't change")
	assert.Nil(t, empty.Library)
}

// While the cache is full, GetSettings never reads the database: a row changed behind its back
// is only seen after a restart.
func TestSettingsCharacterizationCacheHidesDirectDatabaseWrites(t *testing.T) {
	database := newSettingsTestDatabase(t)

	in := savedSettings()
	_, err := database.UpsertSettings(in)
	require.NoError(t, err)

	require.NoError(t, database.Handle().Gorm().Model(&models.Settings{}).Where("id = ?", 1).
		Update("auto_play_next_episode", false).Error)

	got, err := database.GetSettings()
	require.NoError(t, err)
	assert.Equal(t, in, got)
	assert.True(t, got.Library.AutoPlayNextEpisode, "the cache wins over the database")

	forgetCachedSettings(t, database)
	got, err = database.GetSettings()
	require.NoError(t, err)
	assert.False(t, got.Library.AutoPlayNextEpisode, "after a restart the database value is read")
}

// After a restart with saved settings, the first GetSettings reads the row once (a new value
// with the saved values) and caches it.
func TestSettingsCharacterizationRestartLoadsTheSavedSettings(t *testing.T) {
	database := newSettingsTestDatabase(t)

	in := savedSettings()
	_, err := database.UpsertSettings(in)
	require.NoError(t, err)

	forgetCachedSettings(t, database)
	loaded, err := database.GetSettings()
	require.NoError(t, err)
	assert.NotSame(t, in, loaded)
	assert.Equal(t, loaded, cachedSettings(t, database))
	assert.NotSame(t, loaded, cachedSettings(t, database), "the caller gets a copy (#331)")
	assert.Equal(t, uint(1), loaded.ID)
	require.NotNil(t, loaded.Library)
	assert.Equal(t, "/anime", loaded.Library.LibraryPath)
	assert.True(t, loaded.Library.AutoPlayNextEpisode)
	assert.Equal(t, "none", loaded.Library.TorrentProvider)
	assert.Empty(t, loaded.Library.LibraryPaths)
	require.NotNil(t, loaded.MediaPlayer)
	assert.Equal(t, "mpv", loaded.MediaPlayer.Default)
	require.NotNil(t, loaded.Torrent)
	assert.Equal(t, "192.0.2.10", loaded.Torrent.QBittorrentHost)
	require.NotNil(t, loaded.Anilist)
	assert.True(t, loaded.Anilist.HideAudienceScore)
	// A section saved as nil comes back nil, except Discord on the first save: a new
	// installation starts with "use the media title as the status" on (#337).
	assert.Nil(t, loaded.Nakama)
	require.NotNil(t, loaded.Discord)
	assert.True(t, loaded.Discord.RichPresenceUseMediaTitleStatus)

	again, err := database.GetSettings()
	require.NoError(t, err)
	assert.Equal(t, loaded, again)

	paths, err := database.GetAllLibraryPathsFromSettings()
	require.NoError(t, err)
	assert.Equal(t, []string{"/anime"}, paths)
	enabled, err := database.AutoUpdateProgressIsEnabled()
	require.NoError(t, err)
	assert.False(t, enabled)
}

// Every reader gets its own copy (#331): a caller that changes the settings it got (as some
// handlers do before saving) changes nothing for the others until it saves. Before, every reader
// shared one value and such a change was everyone's at once, even if it was never saved.
func TestSettingsCharacterizationReadersGetTheirOwnCopy(t *testing.T) {
	database := newSettingsTestDatabase(t)

	_, err := database.UpsertSettings(savedSettings())
	require.NoError(t, err)

	a, err := database.GetSettings()
	require.NoError(t, err)
	a.Library.AutoPlayNextEpisode = false

	b, err := database.GetSettings()
	require.NoError(t, err)
	assert.NotSame(t, a, b)
	assert.True(t, b.Library.AutoPlayNextEpisode, "the unsaved change is only the caller's")

	forgetCachedSettings(t, database)
	c, err := database.GetSettings()
	require.NoError(t, err)
	assert.True(t, c.Library.AutoPlayNextEpisode, "the unsaved change is lost on restart")
}

// A failed save leaves the cache as it was.
func TestSettingsCharacterizationFailedSaveKeepsTheCache(t *testing.T) {
	database := newSettingsTestDatabase(t)

	in := savedSettings()
	_, err := database.UpsertSettings(in)
	require.NoError(t, err)

	sqlDB, err := database.Handle().Gorm().DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	next := savedSettings()
	next.Library.AutoPlayNextEpisode = false
	_, err = database.UpsertSettings(next)
	require.Error(t, err)

	got, err := database.GetSettings()
	require.NoError(t, err, "answered from the cache, the closed database isn't read")
	assert.Equal(t, in, got)
}
