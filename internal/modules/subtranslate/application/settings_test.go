package application_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/domain/translate"
)

// The maintainer's choice: Qwen3-4B on llama-swap as the default preset "equilibrado", whose
// llama-swap model name is "equilibrado"; the server never downloads models.
func TestDefaultPresetIsEquilibrado(t *testing.T) {
	st := application.DefaultSettings()
	require.Equal(t, translate.PresetBalanced, st.DefaultPreset)
	require.Equal(t, "equilibrado", st.ModelFor(st.DefaultPreset))
	require.Equal(t, application.DefaultURL, st.URL)
	require.Equal(t, "es-419", st.DefaultTarget)
	require.Equal(t, "keep", st.Honorifics)
}

// A profile only switches automatic translation on or off; the gap display, the variant and the
// preset come from the server.
func TestTranslationChoicesComeFromTheServer(t *testing.T) {
	st := application.DefaultSettings()
	st.GapFallback, st.DefaultTarget, st.DefaultPreset = "none", "es-ES", "calidad"
	st = st.Normalize()
	off := false
	p := application.ResolvePrefs(application.PrefsValues{AutoTranslate: &off}, st)
	require.False(t, p.AutoTranslate)
	require.Equal(t, "none", p.GapFallback)
	require.Equal(t, "es-ES", p.Target)
	require.Equal(t, "calidad", p.Preset)
	require.True(t, application.ResolvePrefs(application.PrefsValues{}, application.DefaultSettings()).AutoTranslate, "on by default")
	require.Equal(t, "source", application.DefaultSettings().Normalize().GapFallback)
}
