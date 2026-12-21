package translate

import (
	"testing"

	"seanime/internal/modules/subtranslate/domain/lang"
	"seanime/internal/modules/subtranslate/domain/markers"
)

func TestCheckLine(t *testing.T) {
	pair, _ := lang.Default().NewPair("en", "es-419")
	det := lang.NewDetector(pair)
	src := func(s string) markers.Masked { return markers.Masked{Text: s, Tags: []string{`{\i1}`, `{\i0}`}} }
	cases := []struct {
		name, in, out string
		want          string
	}{
		{"fine", "I ⟦1⟧swear⟦2⟧ it was not my fault!", "Te ⟦1⟧juro⟦2⟧ que no fue mi culpa.", ""},
		{"empty", "I ⟦1⟧swear⟦2⟧ it was not my fault!", "  ", IssueEmpty},
		{"tags", "I ⟦1⟧swear⟦2⟧ it was not my fault!", "Te juro⟦2⟧ que no fue mi culpa.", IssueTags},
		{"english", "I ⟦1⟧swear⟦2⟧ it was not my fault!", "I ⟦1⟧swear⟦2⟧ it was not my fault, you know!", IssueLanguage},
		{"numbers", "Meet me at ⟦1⟧7⟦2⟧ in the station, okay?", "Nos vemos a las ⟦1⟧siete⟦2⟧ en la estación, ¿sí?", IssueNumbers},
		{"note", "I ⟦1⟧swear⟦2⟧ it was not my fault!", "Te ⟦1⟧juro⟦2⟧ que no fue mi culpa (TL: pun).", IssueNote},
		{"length", "I ⟦1⟧swear⟦2⟧ it was not my fault!", "⟦1⟧Sí⟦2⟧", IssueLength},
		{"breaks", "I ⟦1⟧swear⟦2⟧ it was not my fault!", "Te ⟦1⟧juro⟦2⟧⟦N⟧que no⟦N⟧fue mi culpa.", IssueBreaks},
	}
	for _, c := range cases {
		got := CheckLine(det, src(c.in), c.out, nil, nil)
		if c.want == "" && len(got) != 0 || c.want != "" && (len(got) == 0 || got[0] != c.want) {
			t.Errorf("%s: %v, want %q", c.name, got, c.want)
		}
	}
	ctx := map[string]bool{Normalize("Vamos a la estación ahora"): true}
	if got := CheckLine(det, markers.Masked{Text: "I will wait for you here."}, "Vamos a la estación ahora", ctx, nil); len(got) == 0 || got[len(got)-1] != IssueContext {
		t.Errorf("copied context: %v", got)
	}
}
