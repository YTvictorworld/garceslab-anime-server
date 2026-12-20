package db_test

import (
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Characterization tests of the library's tables in seanime.db (refactor step S-17c moves them to
// the library module): the silenced media entries (the "don't show missing episodes" switch of
// an anime) and the "auto update progress" switch the progress tracking reads. They lock what the
// repository does today, right or wrong, on a test database.

func newLibraryTestDatabase(t *testing.T) *db.Database {
	t.Helper()
	return newSettingsTestDatabase(t)
}

// With nothing saved: the list is empty, the ids are an empty (non-nil) slice, and reading one
// entry is gorm's "record not found" error.
func TestLibraryCharacterizationSilencedMediaEmpty(t *testing.T) {
	database := newLibraryTestDatabase(t)

	entries, err := database.GetSilencedMediaEntries()
	require.NoError(t, err)
	assert.Empty(t, entries)

	ids, err := database.GetSilencedMediaEntryIds()
	require.NoError(t, err)
	assert.NotNil(t, ids)
	assert.Empty(t, ids)

	got, err := database.GetSilencedMediaEntry(21)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	assert.Nil(t, got)
}

// An entry's primary key is the media id. Inserting it twice keeps one row (an upsert); deleting
// one that isn't there is not an error.
func TestLibraryCharacterizationSilencedMediaInsertAndDelete(t *testing.T) {
	database := newLibraryTestDatabase(t)

	require.NoError(t, database.InsertSilencedMediaEntry(21))
	require.NoError(t, database.InsertSilencedMediaEntry(5))
	require.NoError(t, database.InsertSilencedMediaEntry(21))

	ids, err := database.GetSilencedMediaEntryIds()
	require.NoError(t, err)
	assert.ElementsMatch(t, []int{5, 21}, ids)

	entries, err := database.GetSilencedMediaEntries()
	require.NoError(t, err)
	assert.Len(t, entries, 2)

	got, err := database.GetSilencedMediaEntry(21)
	require.NoError(t, err)
	assert.Equal(t, uint(21), got.ID)
	assert.False(t, got.CreatedAt.IsZero())

	require.NoError(t, database.DeleteSilencedMediaEntry(21))
	require.NoError(t, database.DeleteSilencedMediaEntry(999))
	ids, err = database.GetSilencedMediaEntryIds()
	require.NoError(t, err)
	assert.Equal(t, []int{5}, ids)
}

// A broken table: the list read fails with a nil list, the ids read fails with an empty slice.
func TestLibraryCharacterizationSilencedMediaErrors(t *testing.T) {
	database := newLibraryTestDatabase(t)
	require.NoError(t, database.Handle().Gorm().Migrator().DropTable(&models.SilencedMediaEntry{}))

	entries, err := database.GetSilencedMediaEntries()
	assert.Error(t, err)
	assert.Nil(t, entries)

	ids, err := database.GetSilencedMediaEntryIds()
	assert.Error(t, err)
	assert.NotNil(t, ids)
	assert.Empty(t, ids)

	assert.Error(t, database.InsertSilencedMediaEntry(1))
	assert.Error(t, database.DeleteSilencedMediaEntry(1))
}

// "Auto update progress" is read from the global settings (through the settings cache). With no
// settings row yet, or a saved row without a library section, it is off (regression test for
// #218: it used to panic on the nil library section).
func TestLibraryCharacterizationAutoUpdateProgressSwitch(t *testing.T) {
	database := newLibraryTestDatabase(t)

	on, err := database.AutoUpdateProgressIsEnabled()
	require.NoError(t, err, "no settings saved yet")
	assert.False(t, on)

	_, err = database.UpsertSettings(&models.Settings{BaseModel: models.BaseModel{ID: 1}})
	require.NoError(t, err)
	on, err = database.AutoUpdateProgressIsEnabled()
	require.NoError(t, err, "saved without a library section")
	assert.False(t, on)

	_, err = database.UpsertSettings(&models.Settings{BaseModel: models.BaseModel{ID: 1}, Library: &models.LibrarySettings{}})
	require.NoError(t, err)
	on, err = database.AutoUpdateProgressIsEnabled()
	require.NoError(t, err)
	assert.False(t, on)

	_, err = database.UpsertSettings(&models.Settings{BaseModel: models.BaseModel{ID: 1},
		Library: &models.LibrarySettings{AutoUpdateProgress: true}})
	require.NoError(t, err)
	on, err = database.AutoUpdateProgressIsEnabled()
	require.NoError(t, err)
	assert.True(t, on)

	// A failed read of the settings is returned as an error (only when nothing is cached).
	database.SettingsStore().Set(nil)
	require.NoError(t, database.Handle().Gorm().Migrator().DropTable(&models.Settings{}))
	_, err = database.AutoUpdateProgressIsEnabled()
	assert.Error(t, err)
}
