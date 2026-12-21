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
