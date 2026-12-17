package anime_test

import (
	"seanime/internal/modules/catalog/contracts/anime"
	"testing"

	"github.com/stretchr/testify/require"
)

// WaitsForLanguage: only the "wait" choice waits; a nil profile doesn't.
func TestCharAutoSelectProfileWaitsForLanguage(t *testing.T) {
	var nilProfile *anime.AutoSelectProfile
	require.False(t, nilProfile.WaitsForLanguage())
	require.False(t, (&anime.AutoSelectProfile{}).WaitsForLanguage())
	require.False(t, (&anime.AutoSelectProfile{UncachedLanguage: anime.AutoSelectUncachedLanguageInstant}).WaitsForLanguage())
	require.True(t, (&anime.AutoSelectProfile{UncachedLanguage: anime.AutoSelectUncachedLanguageWait}).WaitsForLanguage())
}
