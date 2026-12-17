package db

import (
	"seanime/internal/database/models"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Characterization tests of the debrid settings and the dummy debrid settings caches (refactor
// step S-13, like the app settings ones of S-07): they lock what the Get/Upsert pairs do today,
// right or wrong, so that moving the caches keeps it.

// forgetCachedDebridSettings empties both debrid caches, as a restart of the server does.
func forgetCachedDebridSettings(t *testing.T, database *Database) {
	t.Helper()
	CurrentDebridSettings = nil
	CurrentDummyDebridSettings = nil
}

func newDebridSettingsTestDatabase(t *testing.T) *Database {
	t.Helper()
	database := newSettingsTestDatabase(t)
	forgetCachedDebridSettings(t, database)
	t.Cleanup(func() { forgetCachedDebridSettings(t, database) })
	return database
}

func savedDebridSettings() *models.DebridSettings {
	return &models.DebridSettings{
		BaseModel:                    models.BaseModel{ID: 1},
		Enabled:                      true,
		Provider:                     "torbox",
		ApiKey:                       "test-key",
		IncludeDebridStreamInLibrary: true,
		StreamAutoSelect:             true,
		StreamPreferredResolution:    "1080",
	}
}

// With nothing saved, both Gets say "not found" and cache nothing.
func TestDebridSettingsCharacterizationEmptyDatabase(t *testing.T) {
	database := newDebridSettingsTestDatabase(t)

	got, found := database.GetDebridSettings()
	assert.False(t, found)
	assert.Nil(t, got)

	dummy, found := database.GetDummyDebridSettings()
	assert.False(t, found)
	assert.Nil(t, dummy)
}

// Upsert caches the caller's own value: later Gets return that same pointer and never read the
// database, so a row changed behind its back is only seen after a restart.
func TestDebridSettingsCharacterizationUpsertCachesTheCallersValue(t *testing.T) {
	database := newDebridSettingsTestDatabase(t)

	in := savedDebridSettings()
	out, err := database.UpsertDebridSettings(in)
	require.NoError(t, err)
	assert.Same(t, in, out)

	require.NoError(t, database.gormdb.Model(&models.DebridSettings{}).Where("id = ?", 1).Update("provider", "realdebrid").Error)

	got, found := database.GetDebridSettings()
	require.True(t, found)
	assert.Same(t, in, got)
	assert.Equal(t, "torbox", got.Provider, "the cache wins over the database")

	forgetCachedDebridSettings(t, database)
	got, found = database.GetDebridSettings()
	require.True(t, found)
	assert.Equal(t, "realdebrid", got.Provider, "after a restart the database value is read")
}

// After a restart, GetDebridSettings reads the row on every call and never caches it (a new
// value each time); only Upsert fills the cache.
func TestDebridSettingsCharacterizationReadIsNotCached(t *testing.T) {
	database := newDebridSettingsTestDatabase(t)

	in := savedDebridSettings()
	_, err := database.UpsertDebridSettings(in)
	require.NoError(t, err)
	forgetCachedDebridSettings(t, database)

	first, found := database.GetDebridSettings()
	require.True(t, found)
	assert.NotSame(t, in, first)
	assert.Equal(t, uint(1), first.ID)
	assert.True(t, first.Enabled)
	assert.Equal(t, "torbox", first.Provider)
	assert.Equal(t, "test-key", first.ApiKey)
	assert.True(t, first.IncludeDebridStreamInLibrary)
	assert.True(t, first.StreamAutoSelect)
	assert.Equal(t, "1080", first.StreamPreferredResolution)

	second, found := database.GetDebridSettings()
	require.True(t, found)
	assert.NotSame(t, first, second)
	assert.Equal(t, first, second)
}

// The dummy settings: Upsert always saves row 1 and caches the caller's value; after a restart
// the first Get reads the row and caches it (unlike the debrid settings).
func TestDummyDebridSettingsCharacterization(t *testing.T) {
	database := newDebridSettingsTestDatabase(t)

	in := &models.DummyDebridSettings{
		Enabled:      true,
		ProfileName:  "Slow",
		Files:        models.DummyDebridFiles{{ID: "1", Path: "Show/ep01.mkv", Name: "ep01.mkv", EpisodeNumber: 1}},
		ReadyDelayMs: 1500,
		ChunkSize:    4096,
	}
	out, err := database.UpsertDummyDebridSettings(in)
	require.NoError(t, err)
	assert.Same(t, in, out)
	assert.Equal(t, uint(1), in.ID, "Upsert sets the id")

	got, found := database.GetDummyDebridSettings()
	require.True(t, found)
	assert.Same(t, in, got)

	forgetCachedDebridSettings(t, database)
	loaded, found := database.GetDummyDebridSettings()
	require.True(t, found)
	assert.NotSame(t, in, loaded)
	assert.Equal(t, "Slow", loaded.ProfileName)
	assert.Equal(t, models.DummyDebridFiles{{ID: "1", Path: "Show/ep01.mkv", Name: "ep01.mkv", EpisodeNumber: 1}}, loaded.Files)
	assert.Equal(t, 1500, loaded.ReadyDelayMs)

	again, found := database.GetDummyDebridSettings()
	require.True(t, found)
	assert.Same(t, loaded, again, "the first read is cached")
}

// The two caches are separate: saving one doesn't fill or empty the other.
func TestDebridSettingsCharacterizationCachesAreSeparate(t *testing.T) {
	database := newDebridSettingsTestDatabase(t)

	_, err := database.UpsertDebridSettings(savedDebridSettings())
	require.NoError(t, err)
	dummy, found := database.GetDummyDebridSettings()
	assert.False(t, found)
	assert.Nil(t, dummy)

	in := &models.DummyDebridSettings{Enabled: true}
	_, err = database.UpsertDummyDebridSettings(in)
	require.NoError(t, err)
	got, found := database.GetDebridSettings()
	require.True(t, found)
	assert.Equal(t, "torbox", got.Provider)
}

// The transfer hashes of a debrid provider (Premiumize): one row per provider and transfer.
func TestDebridTransferHashes(t *testing.T) {
	database := newSettingsTestDatabase(t)

	rows, err := database.GetDebridTransferHashes("premiumize")
	require.NoError(t, err)
	assert.Empty(t, rows)

	require.NoError(t, database.UpsertDebridTransferHash("premiumize", "tr-1", "aaa"))
	require.NoError(t, database.UpsertDebridTransferHash("premiumize", "tr-1", "bbb"))
	require.NoError(t, database.UpsertDebridTransferHash("other", "tr-1", "ccc"))

	rows, err = database.GetDebridTransferHashes("premiumize")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "tr-1", rows[0].TransferID)
	assert.Equal(t, "bbb", rows[0].Hash)
	assert.Equal(t, "premiumize", rows[0].Provider)

	require.NoError(t, database.DeleteDebridTransferHash("premiumize", "tr-1"))
	rows, err = database.GetDebridTransferHashes("premiumize")
	require.NoError(t, err)
	assert.Empty(t, rows)
	rows, err = database.GetDebridTransferHashes("other")
	require.NoError(t, err)
	assert.Len(t, rows, 1)
}
