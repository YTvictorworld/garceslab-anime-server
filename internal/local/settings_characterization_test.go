package local

import (
	"seanime/internal/util"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Characterization tests of the offline-mode settings (refactor step S-07, PLAN §8.6): they lock
// what GetSettings and SaveSettings do today. Unlike the app settings, these are never cached:
// SaveSettings empties the cache and nothing fills it, so every GetSettings reads the database.

func newLocalSettingsTestDatabase(t *testing.T) *Database {
	t.Helper()
	t.Setenv("TEST_ENV", "")
	t.Cleanup(func() { CurrSettings = nil })
	CurrSettings = nil
	ldb, err := newLocalSyncDatabase(t.TempDir(), "local_settings_test", util.NewLogger())
	require.NoError(t, err)
	return ldb
}

// cachedLocalSettings is what the cache holds now.
func cachedLocalSettings(t *testing.T, _ *Database) *Settings {
	t.Helper()
	return CurrSettings
}

func countLocalSettingsRows(t *testing.T, ldb *Database) int64 {
	t.Helper()
	var n int64
	require.NoError(t, ldb.gormdb.Model(&Settings{}).Count(&n).Error)
	return n
}

// With nothing saved, GetSettings saves and returns {ID 1, Updated false}; nothing is cached.
func TestLocalSettingsCharacterizationEmptyDatabase(t *testing.T) {
	ldb := newLocalSettingsTestDatabase(t)

	s := ldb.GetSettings()
	require.NotNil(t, s)
	assert.Equal(t, uint(1), s.ID)
	assert.False(t, s.Updated)
	assert.Equal(t, int64(1), countLocalSettingsRows(t, ldb), "the first read creates the row")
	assert.Nil(t, cachedLocalSettings(t, ldb))

	again := ldb.GetSettings()
	assert.NotSame(t, s, again, "every read is a new value")
	assert.Equal(t, uint(1), again.ID)
	assert.False(t, again.Updated)
}

// A save is seen by the next read, a row changed behind the database's back too: every read
// goes to the database.
func TestLocalSettingsCharacterizationEveryReadGoesToTheDatabase(t *testing.T) {
	ldb := newLocalSettingsTestDatabase(t)

	require.NoError(t, ldb.SaveSettings(&Settings{Updated: true}))
	assert.Nil(t, cachedLocalSettings(t, ldb), "saving empties the cache")

	s := ldb.GetSettings()
	assert.Equal(t, uint(1), s.ID, "SaveSettings always writes row 1")
	assert.True(t, s.Updated)
	assert.Nil(t, cachedLocalSettings(t, ldb), "reading doesn't fill the cache")

	require.NoError(t, ldb.gormdb.Model(&Settings{}).Where("id = ?", 1).Update("updated", false).Error)
	assert.False(t, ldb.GetSettings().Updated)
	assert.Equal(t, int64(1), countLocalSettingsRows(t, ldb))
}
