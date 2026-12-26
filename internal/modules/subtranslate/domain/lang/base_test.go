package lang_test

import (
	"testing"

	"seanime/internal/modules/releases/application/trackprobe"
	"seanime/internal/modules/subtranslate/domain/lang"
)

// The domain keeps its own copy of the language table; it must give the same keys as the
// track probe, which decides whether a release "has Spanish".
func TestBaseKeyMatchesTrackProbe(t *testing.T) {
	probe := trackprobe.NewLanguages()
	for _, v := range []string{"es-419", "es-ES", "spa", "Español", "Latino", "eng", "English", "fre", "fra", "French",
		"pt-BR", "por", "ger", "deu", "ita", "jpn", "日本語", "rus", "ara", "chi", "zh-Hans", "kor", "klingon", ""} {
		if got, want := lang.BaseKey(v), probe.Normalize(v); got != want {
			t.Errorf("BaseKey(%q) = %q, track probe says %q", v, got, want)
		}
	}
}
