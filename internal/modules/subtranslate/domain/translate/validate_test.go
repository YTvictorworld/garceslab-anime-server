package translate

import (
	"slices"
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

// The last guard: whatever path a translation came by, leftovers of the reply format are a
// blocking issue (the strings are the ones a real episode ended with).
func TestCheckLineRejectsFormatLeftovers(t *testing.T) {
	pair, _ := lang.Default().NewPair("en", "es-419")
	det := lang.NewDetector(pair)
	cases := []struct{ src, out string }{
		{"What are you doing here⟦N⟧so early in the morning?", "¿Qué haces aquí⟦N⟧tan temprano en la mañana?],[83,"},
		{"What?", "¿Qué?],[85,"},
		{"Did you do it alone?", "¿Lo hiciste solo?],[86,"},
		{"Good morning!", "¡Buenos días!],[91,"},
		{"Phew, phew, phew, phew, phew!", "¡Uf, uff, uff, uff, uff!],[150,"},
	}
	for _, c := range cases {
		got := CheckLine(det, markers.Masked{Text: c.src}, c.out, nil, nil)
		found := false
		for _, is := range got {
			found = found || is == IssueFormat
		}
		if !found {
			t.Errorf("%q: %v, want %q", c.out, got, IssueFormat)
		}
	}
	for _, s := range []string{
		`¿Qué haces aquí\Ntan temprano en la mañana?],[83,`, `¿Qué?],[85,`, `¿Lo hiciste solo?],[86,`,
		`¡Buenos días!],[91,`, `¡Uf, uff, uff, uff, uff!],[150,`, `¿Qué? [85,"Sí`, `{"id":"b1"`, `"t":[[1,`,
	} {
		if !HasFormatDebris(s) {
			t.Errorf("%q: format leftovers not seen", s)
		}
	}
	for _, s := range []string{
		"¡Buenos días!", `Dijo "ya voy", y se fue.`, "[Música]", "Son las 3, [risas] ¿sí?", "¿Qué? ¡No!", "Tengo 85, no 86.",
		"[Risas], [Aplausos]", "[Música], [Gritos]", `[Cartel: "Cerrado"]`, `[Cantando "Feliz cumpleaños"]`, `Dijo "ya"], y se fue`,
		`¿Qué?"]`, `[1, 2, 3]`, `La "t": de "tú"`,
	} {
		if HasFormatDebris(s) {
			t.Errorf("%q: a normal line taken for format leftovers", s)
		}
	}
	// A source that has the same pattern (a line about code, say) may keep it.
	if got := CheckLine(det, markers.Masked{Text: `Type ],[2, to go on`}, `Escribe ],[2, para seguir`, nil, nil); slices.Contains(got, IssueFormat) {
		t.Errorf("pattern also in the source: %v", got)
	}
}
