package db_bridge

import (
	"seanime/internal/testutil"
	"seanime/internal/modules/catalog/contracts/anime"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Characterization test (refactor step S-19): the server's auto-select profile through the "row
// not found" path of the database. db_bridge stops importing GORM in S-19; without a saved
// profile the lookups must still answer an empty profile and no error, and "find" must say there
// is none.
func TestCharacterizationGlobalAutoSelectProfile(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	logger := zerolog.Nop()
	database, err := testutil.OpenDatabase("", "seanime", &logger)
	require.NoError(t, err)

	got, err := GetGlobalAutoSelectProfile(database)
	require.NoError(t, err, "no saved profile is not an error")
	assert.Equal(t, &anime.AutoSelectProfile{}, got)
	_, found := FindAutoSelectProfile(database)
	assert.False(t, found)

	// Saving creates the profile, saving again updates the same row.
	require.NoError(t, SaveAutoSelectProfile(database, &anime.AutoSelectProfile{Resolutions: []string{"1080p"}}))
	first, err := GetGlobalAutoSelectProfile(database)
	require.NoError(t, err)
	require.NotZero(t, first.DbID)
	require.NoError(t, SaveAutoSelectProfile(database, &anime.AutoSelectProfile{Resolutions: []string{"720p"}}))
	second, found := FindAutoSelectProfile(database)
	require.True(t, found)
	assert.Equal(t, first.DbID, second.DbID)
	assert.Equal(t, []string{"720p"}, second.Resolutions)

	// Deleting it brings back the empty answer.
	require.NoError(t, DeleteAutoSelectProfile(database))
	got, err = GetGlobalAutoSelectProfile(database)
	require.NoError(t, err)
	assert.Equal(t, &anime.AutoSelectProfile{}, got)
}
