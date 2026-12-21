package domain

import "testing"

func TestForPromptPicksOnlyWhatAppears(t *testing.T) {
	entries := []GlossaryEntry{
		{Source: "Black Bulls", Target: "Toros Negros", Kind: GlossaryName},
		{Source: "Asta", Target: "Asta", Kind: GlossaryName, Locked: true},
		{Source: "Grimoire", Target: "Grimorio", Kind: GlossaryTerm},
		{Source: "pun", Target: "x", Kind: GlossaryDoubt},
	}
	got := ForPrompt(entries, []string{"Asta joined the Black Bulls!", "a pun"})
	if len(got) != 2 || got[0].Source != "Asta" {
		t.Fatalf("locked first, only entries in the text, doubts left out: %+v", got)
	}
	many := make([]GlossaryEntry, 0, 40)
	text := ""
	for i := 0; i < 40; i++ {
		w := "Name" + string(rune('A'+i%26)) + string(rune('a'+i/26))
		many = append(many, GlossaryEntry{Source: w, Target: w, Kind: GlossaryName})
		text += w + " "
	}
	if got := ForPrompt(many, []string{text}); len(got) != MaxPromptGlossary {
		t.Fatalf("at most %d: %d", MaxPromptGlossary, len(got))
	}
}

func TestMergeNeverOverwritesLocked(t *testing.T) {
	ex := []GlossaryEntry{{Source: "Asta", Target: "Asta", Locked: true, Origin: OriginUser}}
	got := Merge(ex, []GlossaryEntry{{Source: "asta", Target: "Aster", Origin: OriginAuto}, {Source: "Yuno", Target: "Yuno", Origin: OriginAuto}})
	if len(got) != 2 || got[0].Target != "Asta" {
		t.Fatalf("%+v", got)
	}
	got = Merge(got, []GlossaryEntry{{Source: "Asta", Target: "Asta-kun", Origin: OriginUser, Locked: true}})
	if got[0].Target != "Asta-kun" {
		t.Fatal("a user correction replaces")
	}
}

func TestMemoryEntries(t *testing.T) {
	pairs := []TranslatedPair{
		{"Where is Kotori now?", "¿Dónde está Kotori ahora?"},
		{"I saw Kotori yesterday.", "Vi a Kotori ayer."},
		{"Tell Kotori I said hi.", "Dile a Kotori que la saludé."},
		{"The Wind blew.", "El viento sopló."},
	}
	got := MemoryEntries(5, pairs, 3)
	if len(got) != 1 || got[0].Source != "Kotori" || got[0].Origin != OriginAuto || !got[0].Review {
		t.Fatalf("%+v", got)
	}
}

func TestAcceptProposals(t *testing.T) {
	props := []GlossaryProposal{
		{Source: "Bankai", Target: "Bankai", Kind: "term"},
		{Source: "invented", Target: "x", Kind: "term"},
		{Source: "Hollow", Target: "Hueco", Kind: "weird"},
		{Source: "Soul Society", Target: "Sociedad de Almas", Kind: "name"},
		{Source: "Hollow", Target: "Hueco", Kind: "term"},
		{Source: "Captain", Target: "Capitán", Kind: "term"},
	}
	got := AcceptProposals(1, props, []string{"Bankai! The Soul Society sent a Hollow and the Captain."})
	if len(got) != 3 || got[0].Source != "Bankai" || got[1].Source != "Soul Society" || got[2].Source != "Hollow" {
		t.Fatalf("source must be in the chunk, known kinds, at most 3: %+v", got)
	}
}

func TestSeedEntries(t *testing.T) {
	got := SeedEntries(1, []string{"Asta Staria", "Yuno", "asta staria"}, []string{"Black Clover"})
	want := []string{"Asta Staria", "Asta", "Yuno", "Black Clover"}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i, w := range want {
		if got[i].Source != w || got[i].Target != w {
			t.Fatalf("%d: %+v", i, got[i])
		}
	}
}
