package autoselect

// Benchmarks of ranking a search (filterAndSort) and of reading the language hints, source and
// trusted source of release names (the hint path). The name rules are built once
// (NewNameRules), as releases.New does: building them on every call made both several times
// slower (review of #232). Run:
//
//	go test ./internal/modules/releases/application/autoselect -run '^$' -bench . -benchtime 2s -count 3

import (
	"context"
	"testing"

	"seanime/internal/modules/catalog/contracts/anime"
)

func BenchmarkFilterAndSort(b *testing.B) {
	s := newTestAutoSelect()
	p := &anime.AutoSelectProfile{Resolutions: []string{"1080p"}, PreferredLanguages: []string{"Spanish"}}
	ctx := context.WithValue(context.Background(), hintLanguagesKey, []string{"es", "en"})
	torrents := characterizationTorrents()
	b.ReportAllocs()
	for b.Loop() {
		_ = s.filterAndSort(ctx, torrents, p, nil)
	}
}

func BenchmarkNameHints(b *testing.B) {
	rules := NewNameRules(nil)
	pref := NewTrackPreferenceWith(rules.Languages(), "spa, es-419, english", "spa, jpn", "")
	torrents := characterizationTorrents()
	b.ReportAllocs()
	for b.Loop() {
		for _, t := range torrents {
			_ = rules.SubtitleHints(t.Name)
			_, _ = rules.SourceSubtitleGuess(t.Name)
			_ = rules.sourceLabel(t)
			_ = pref.hintScore(rules, t.Name)
		}
	}
}
