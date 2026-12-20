package playlists

import (
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	anime "seanime/internal/library/entries"
	"seanime/internal/releases/localfile"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Characterization tests of the playlist queries over seanime.db (moved from
// internal/database/db_bridge with the queries, refactor step S-17d). They lock what the code
// does today, right or wrong, on a test database.

func newBridgeTestDatabase(t *testing.T) *db.Database {
	t.Helper()
	database, err := testutil.OpenDatabase(t.TempDir(), "bridge_test", util.NewLogger())
	require.NoError(t, err)
	return database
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
	require.NoError(t, database.Handle().Gorm().Create(&models.Playlist{Name: "broken", Value: []byte("{not json")}).Error)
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
	require.NoError(t, database.Handle().Gorm().Create(&models.PlaylistEntry{Name: "broken", Value: []byte("[")}).Error)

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
