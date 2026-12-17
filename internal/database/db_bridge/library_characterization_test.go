package db_bridge

import (
	"seanime/internal/database/db"
	"seanime/internal/database/models"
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
	files, id := LocalFilesCache()
	SetLocalFilesCache(mo.None[[]*localfile.LocalFile](), 0)
	t.Cleanup(func() { SetLocalFilesCache(files, id) })
}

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
