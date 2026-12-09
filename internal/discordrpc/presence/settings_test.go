package discordrpc_presence

import (
	"seanime/internal/database/models"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// TestSetSettingsDoesNotChangeTheGivenSettings: the value SetSettings gets is the shared settings,
// which other goroutines read at the same time (to answer the API, for example), so it must keep
// its own copy and never write into the caller's value (#109).
func TestSetSettingsDoesNotChangeTheGivenSettings(t *testing.T) {
	p := New(nil, new(zerolog.Nop()))

	given := &models.DiscordSettings{
		EnableRichPresence:                 false, // no Discord client in a test
		EnableAnimeRichPresence:            true,
		RichPresenceUseMediaTitleStatus:    true,
		RichPresenceShowAniListMediaButton: true,
	}
	before := *given

	p.SetSettings(given)

	require.Equal(t, before, *given, "SetSettings changed the caller's settings")
	require.NotSame(t, given, p.settings)
	require.True(t, p.settings.EnableAnimeRichPresence)
	// The two retired options are still switched off in the presence's own copy.
	require.False(t, p.settings.RichPresenceUseMediaTitleStatus)
	require.False(t, p.settings.RichPresenceShowAniListMediaButton)
}
