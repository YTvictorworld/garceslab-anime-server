package domain

import "testing"

func TestKindOf(t *testing.T) {
	for _, tc := range []struct {
		filler, recap bool
		want          Kind
	}{
		{false, false, KindCanon},
		{true, false, KindFiller},
		{false, true, KindRecap},
		{true, true, KindRecap}, // a recap flagged filler too is shown as a recap
	} {
		if got := KindOf(tc.filler, tc.recap); got != tc.want {
			t.Errorf("KindOf(filler=%v, recap=%v) = %q, want %q", tc.filler, tc.recap, got, tc.want)
		}
	}
}

func TestAiring(t *testing.T) {
	for status, want := range map[string]bool{
		"":                 true, // unknown: the shorter refresh interval
		"RELEASING":        true,
		"NOT_YET_RELEASED": true,
		"FINISHED":         false,
		"CANCELLED":        false,
		"HIATUS":           false,
	} {
		if got := Airing(status); got != want {
			t.Errorf("Airing(%q) = %v, want %v", status, got, want)
		}
	}
}
