package db_bridge

import (
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	anime "seanime/internal/library/entries"
	"seanime/internal/releases/localfile"
	"seanime/internal/util"
	"testing"

	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Characterization tests of the library's repositories over seanime.db (refactor step S-17c
// moves the playlist tables to the library module; the local files stay with the scanner, but
// the library and continuity read them through here). They lock what the code does today,
// right or wrong, on a test database.

func newBridgeTestDatabase(t *testing.T) *db.Database {
	t.Helper()
	database, err := db.NewDatabase(t.TempDir(), "bridge_test", util.NewLogger())
	require.NoError(t, err)
	return database
}

// resetLocalFilesCache empties the package's local files cache, as a restart does, and puts the
// previous value back after the test.
func resetLocalFilesCache(t *testing.T) {
	t.Helper()
	files, id := CurrLocalFiles, CurrLocalFilesDbId
	CurrLocalFiles, CurrLocalFilesDbId = mo.None[[]*localfile.LocalFile](), 0
	t.Cleanup(func() { CurrLocalFiles, CurrLocalFilesDbId = files, id })
}

func testEpisode(n int) *anime.PlaylistEpisode {
	return &anime.PlaylistEpisode{Episode: &anime.Episode{EpisodeNumber: n, DisplayTitle: "Episode"}, WatchType: anime.WatchTypeDebrid}
}

// A playlist is saved as a new row (its DbId is ignored and not filled in), read back with its
// episodes, renamed and changed by DbId, and deleted by id.
func TestLibraryBridgeCharacterizationPlaylists(t *testing.T) {
	database := newBridgeTestDatabase(t)

	none, err := GetPlaylists(database)
	require.NoError(t, err)
	assert.NotNil(t, none)
	assert.Empty(t, none)

	p := anime.NewPlaylist("Weekend")
	p.SetEpisodes([]*anime.PlaylistEpisode{testEpisode(1), testEpisode(2)})
	require.NoError(t, SavePlaylist(database, p))
	assert.Zero(t, p.DbId, "SavePlaylist doesn't fill in the new id")

	p.DbId = 1
	require.NoError(t, SavePlaylist(database, p))
	all, err := GetPlaylists(database)
	require.NoError(t, err)
	require.Len(t, all, 2, "saving again inserts a second playlist even with a DbId")
	assert.Equal(t, uint(1), all[0].DbId)
	assert.Equal(t, uint(2), all[1].DbId)
	require.Len(t, all[0].Episodes, 2)
	assert.Equal(t, 2, all[0].Episodes[1].Episode.EpisodeNumber)
	assert.Equal(t, anime.WatchTypeDebrid, all[0].Episodes[1].WatchType)

	light, err := GetPlaylistsWithoutEpisodes(database)
	require.NoError(t, err)
	require.Len(t, light, 2)
	assert.Equal(t, "Weekend", light[0].Name)
	assert.Empty(t, light[0].Episodes)
	assert.NotNil(t, light[0].Episodes)

	one, err := GetPlaylist(database, 1)
	require.NoError(t, err)
	one.Name = "Sunday"
	one.SetEpisodes([]*anime.PlaylistEpisode{testEpisode(3)})
	require.NoError(t, UpdatePlaylist(database, one))
	one, err = GetPlaylist(database, 1)
	require.NoError(t, err)
	assert.Equal(t, "Sunday", one.Name)
	require.Len(t, one.Episodes, 1)
	assert.Equal(t, 3, one.Episodes[0].Episode.EpisodeNumber)

	require.NoError(t, DeletePlaylist(database, 1))
	require.NoError(t, DeletePlaylist(database, 99), "deleting a missing playlist is not an error")
	_, err = GetPlaylist(database, 1)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)

	missing := anime.NewPlaylist("Ghost")
	missing.DbId = 42
	assert.ErrorIs(t, UpdatePlaylist(database, missing), gorm.ErrRecordNotFound)
}

// A row whose episodes aren't valid JSON is skipped by the lists, without an error, and is an
// error when read alone.
func TestLibraryBridgeCharacterizationPlaylistBadRows(t *testing.T) {
	database := newBridgeTestDatabase(t)
	require.NoError(t, database.Gorm().Create(&models.Playlist{Name: "broken", Value: []byte("{not json")}).Error)
	require.NoError(t, SavePlaylist(database, anime.NewPlaylist("ok")))

	all, err := GetPlaylists(database)
	require.NoError(t, err)
	require.Len(t, all, 1)
	assert.Equal(t, "ok", all[0].Name)

	light, err := GetPlaylistsWithoutEpisodes(database)
	require.NoError(t, err)
	assert.Len(t, light, 1)

	_, err = GetPlaylist(database, 1)
	assert.Error(t, err)
}

// The deprecated playlists of local files behave like the playlists, in their own table.
func TestLibraryBridgeCharacterizationLegacyPlaylists(t *testing.T) {
	database := newBridgeTestDatabase(t)

	lfs := localfile.NewTestLocalFiles(localfile.TestLocalFileGroup{LibraryPath: "/library",
		FilePathTemplate: "/library/show/ep-%ep.mkv", MediaID: 21,
		Episodes: []localfile.TestLocalFileEpisode{{Episode: 1, AniDBEpisode: "1", Type: localfile.LocalFileTypeMain},
			{Episode: 2, AniDBEpisode: "2", Type: localfile.LocalFileTypeMain}}})

	p := anime.NewLegacyPlaylist("Old")
	p.SetLocalFiles(lfs)
	require.NoError(t, SaveLegacyPlaylist(database, p))
	require.NoError(t, database.Gorm().Create(&models.PlaylistEntry{Name: "broken", Value: []byte("[")}).Error)

	all, err := GetLegacyPlaylists(database)
	require.NoError(t, err)
	require.Len(t, all, 1, "the broken row is skipped")
	assert.Equal(t, uint(1), all[0].DbId)
	require.Len(t, all[0].LocalFiles, 2)
	assert.Equal(t, lfs[1].Path, all[0].LocalFiles[1].Path)

	one, err := GetLegacyPlaylist(database, 1)
	require.NoError(t, err)
	one.Name = "Older"
	one.SetLocalFiles(lfs[:1])
	require.NoError(t, UpdateLegacyPlaylist(database, one))
	one, err = GetLegacyPlaylist(database, 1)
	require.NoError(t, err)
	assert.Equal(t, "Older", one.Name)
	assert.Len(t, one.LocalFiles, 1)

	_, err = GetLegacyPlaylist(database, 2)
	assert.Error(t, err)
	ghost := anime.NewLegacyPlaylist("Ghost")
	ghost.DbId = 7
	assert.ErrorIs(t, UpdateLegacyPlaylist(database, ghost), gorm.ErrRecordNotFound)
	require.NoError(t, DeleteLegacyPlaylist(database, 1))
	_, err = GetLegacyPlaylist(database, 1)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)

	// Playlists and legacy playlists live in different tables.
	none, err := GetPlaylists(database)
	require.NoError(t, err)
	assert.Empty(t, none)
}

// The local files the library and continuity read: the latest row (highest id) is read once and
// then served from a package-level cache, which Insert and Save replace. With no row, the read is
// gorm's "record not found" error.
func TestLibraryBridgeCharacterizationLocalFiles(t *testing.T) {
	database := newBridgeTestDatabase(t)
	resetLocalFilesCache(t)

	_, _, err := GetLocalFiles(database)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)

	first := localfile.NewTestLocalFiles(localfile.TestLocalFileGroup{LibraryPath: "/library",
		FilePathTemplate: "/library/a/ep-%ep.mkv", MediaID: 1,
		Episodes: []localfile.TestLocalFileEpisode{{Episode: 1, AniDBEpisode: "1", Type: localfile.LocalFileTypeMain}}})
	second := localfile.NewTestLocalFiles(localfile.TestLocalFileGroup{LibraryPath: "/library",
		FilePathTemplate: "/library/b/ep-%ep.mkv", MediaID: 2,
		Episodes: []localfile.TestLocalFileEpisode{{Episode: 1, AniDBEpisode: "1", Type: localfile.LocalFileTypeMain},
			{Episode: 2, AniDBEpisode: "2", Type: localfile.LocalFileTypeMain}}})

	got, err := InsertLocalFiles(database, first)
	require.NoError(t, err)
	assert.Equal(t, first, got, "Insert returns and caches the caller's slice")
	_, err = InsertLocalFiles(database, second)
	require.NoError(t, err)

	lfs, id, err := GetLocalFiles(database)
	require.NoError(t, err)
	assert.Equal(t, uint(2), id)
	assert.Len(t, lfs, 2)

	resetLocalFilesCache(t)
	lfs, id, err = GetLocalFiles(database)
	require.NoError(t, err)
	assert.Equal(t, uint(2), id, "after a restart the newest row is read")
	assert.Len(t, lfs, 2)

	// A row written behind the cache's back is not seen until a restart.
	require.NoError(t, database.Gorm().Create(&models.LocalFiles{Value: []byte("[]")}).Error)
	_, id, err = GetLocalFiles(database)
	require.NoError(t, err)
	assert.Equal(t, uint(2), id)

	saved, err := SaveLocalFiles(database, 1, second[:1])
	require.NoError(t, err)
	assert.Len(t, saved, 1)
	lfs, id, err = GetLocalFiles(database)
	require.NoError(t, err)
	assert.Equal(t, uint(1), id, "Save points the cache at the row it wrote, even an older one")
	assert.Len(t, lfs, 1)

	resetLocalFilesCache(t)
	require.NoError(t, database.Gorm().Create(&models.LocalFiles{Value: []byte("{")}).Error)
	_, _, err = GetLocalFiles(database)
	assert.Error(t, err, "a newest row that isn't valid JSON is an error")
}

// The shelved local files: none saved is (nil, nil); one row (id 1) is overwritten on each save.
func TestLibraryBridgeCharacterizationShelvedLocalFiles(t *testing.T) {
	database := newBridgeTestDatabase(t)

	lfs, err := GetShelvedLocalFiles(database)
	require.NoError(t, err)
	assert.Nil(t, lfs)

	files := localfile.NewTestLocalFiles(localfile.TestLocalFileGroup{LibraryPath: "/library",
		FilePathTemplate: "/library/c/ep-%ep.mkv", MediaID: 3,
		Episodes: []localfile.TestLocalFileEpisode{{Episode: 1, AniDBEpisode: "1", Type: localfile.LocalFileTypeMain},
			{Episode: 2, AniDBEpisode: "2", Type: localfile.LocalFileTypeMain}}})
	require.NoError(t, SaveShelvedLocalFiles(database, files))
	require.NoError(t, SaveShelvedLocalFiles(database, files[:1]))

	lfs, err = GetShelvedLocalFiles(database)
	require.NoError(t, err)
	assert.Len(t, lfs, 1)
	var count int64
	require.NoError(t, database.Gorm().Model(&models.ShelvedLocalFiles{}).Count(&count).Error)
	assert.Equal(t, int64(1), count)
}
