package titlenorm

// Characterization test of the title normalization (refactor step S-14, PR 2 of the grouped
// refactor): what it answers today for a fixed list of titles. It was the local scanner's; the
// torrent analysis's matcher and the extensions' $scannerUtils use it. Moved here without
// changing; this golden file must pass the same before and after. Regenerate only on purpose:
//
//	go test ./<this package> -run Characterization -update-golden

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

func TestCharacterizationTitleNormalization(t *testing.T) {
	var out bytes.Buffer
	titles := []string{"", "Attack on Titan", "Shingeki no Kyojin Season 3 Part 2", "Re:Zero kara Hajimeru Isekai Seikatsu 2nd Season",
		"Kaguya-sama wa Kokurasetai: Ultra Romantic", "Mob Psycho 100 III", "Bleach: Sennen Kessen-hen - Ketsubetsu-tan",
		"Yu Yu Hakusho (1992)", "Fate/stay night [Unlimited Blade Works] 2nd Season", "Gintama°", "Spy x Family Cour 2",
		"The Melancholy of Haruhi Suzumiya (2009)", "Ookami to Koushinryou: Merchant Meets the Wise Wolf", "Oshi no Ko 2nd Season",
		"Dr. Stone: New World Part 2", "Jujutsu Kaisen 0 Movie", "Hunter x Hunter (2011)", "Overlord IV", "86 Eighty-Six",
		"Tokyo 2020", "One Piece Film: Red", "Kimi no Na wa.", "[SubsPlease] Frieren - 01 (1080p)", "The Third Season of Something"}
	for _, title := range titles {
		n := NormalizeTitle(title)
		fmt.Fprintf(&out, "%q\n  %+v\n  part=%d year=%d significant=%v\n", title, *n, ExtractPartNumber(title), ExtractYear(title), GetSignificantTokens(n.Tokens))
	}
	pairs := [][2]string{{"Attack on Titan", "Shingeki no Kyojin"}, {"Attack on Titan Season 2", "Attack on Titan 2nd Season"},
		{"Mob Psycho 100 III", "Mob Psycho 100 Season 3"}, {"Frieren", "Sousou no Frieren"}, {"Hunter x Hunter", "Hunter x Hunter (2011)"},
		{"Bleach", "Bleach: Sennen Kessen-hen"}, {"Re Zero", "Re:Zero kara Hajimeru Isekai Seikatsu"}, {"One Piece", "One Punch Man"}}
	for _, p := range pairs {
		a, b := NormalizeTitle(p[0]), NormalizeTitle(p[1])
		fmt.Fprintf(&out, "%q ~ %q: weighted=%.4f ratio=%.4f containsAll=%v strong=%v dice=%.4f\n", p[0], p[1],
			WeightedTokenMatchRatio(a.Tokens, b.Tokens), TokenMatchRatio(a.Tokens, b.Tokens), ContainsAllTokens(a.Tokens, b.Tokens),
			HasStrongMatch(a.Tokens, b.Tokens), CompareStrings(a.Normalized, b.Normalized))
	}
	for _, w := range []string{"the", "season", "part", "no", "kyojin", "x"} {
		fmt.Fprintf(&out, "noise %q = %v\n", w, IsNoiseWord(w))
	}
	fmt.Fprintf(&out, "RemoveNonAlphanumeric = %q\n", RemoveNonAlphanumeric("Re:Zero - Starting Life (2016)!"))
	checkGolden(t, "title_normalization_characterization.golden", out.Bytes())
}

func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, strings.TrimSpace(string(want)), strings.TrimSpace(string(got)), "the normalization changed (golden file %s)", path)
}
