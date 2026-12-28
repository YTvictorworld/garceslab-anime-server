package core

import (
	"testing"

	"seanime/internal/modules/profiles/contracts/settings"

	"github.com/stretchr/testify/assert"
)

func strPtr(v string) *string { return &v }

// The subtitle-aware auto-select uses the profile's languages shared by the TV and the web
// (#393), including a profile that only set them on the web before the shared section.
func TestTrackPreferenceUsesTheSharedLanguages(t *testing.T) {
	subs, audio, ignored, ok := trackPreferenceOf(&settings.PlayerPrefs{
		Shared: &settings.SharedPlayerPrefs{PreferredSubtitleLanguages: strPtr("es-419"), PreferredAudioLanguages: strPtr("jpn")},
		TV:     &settings.TVPlayerPrefs{PreferredSubtitleLanguages: strPtr("eng"), IgnoredSubtitleLabels: strPtr("signs")},
	})
	assert.True(t, ok)
	assert.Equal(t, []string{"es-419", "jpn", "signs"}, []string{subs, audio, ignored})

	subs, audio, ignored, ok = trackPreferenceOf(&settings.PlayerPrefs{Web: &settings.WebPlayerPrefs{
		VideoCore: []byte(`{"preferredSubtitleLanguage": "spa", "preferredAudioLanguage": "jpn"}`),
	}})
	assert.True(t, ok, "web-only languages saved before the shared section count")
	assert.Equal(t, []string{"spa", "jpn", ""}, []string{subs, audio, ignored})

	_, _, _, ok = trackPreferenceOf(&settings.PlayerPrefs{TV: &settings.TVPlayerPrefs{IgnoredSubtitleLabels: strPtr("signs")}})
	assert.False(t, ok, "no languages: the auto-select profile's languages apply")
	_, _, _, ok = trackPreferenceOf(nil)
	assert.False(t, ok)
}
