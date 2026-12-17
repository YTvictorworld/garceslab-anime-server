package anilist

import (
	"seanime/internal/util/comparison"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The season helpers are copies of internal/util/comparison's (see season.go): they must give
// the same answers.
func TestSeasonHelpersMatchComparison(t *testing.T) {
	values := []string{
		"", "Season 2", "Konosuba Season 3", "Re:Zero 2nd Season", "Attack on Titan Final Season",
		"Overlord II", "Overlord III", "Title IV: Something", "Mob Psycho 100 III", "Some Arc II",
		"Part II", "Konosuba 2", "Konosuba 11", "Show Part 2", "Show Cour 2", "Show OVA 2",
		"Show S02", "Show S2E01", "Show s20", "Shingeki no Kyojin 2期", "第2期", "Second Season",
		"The Tenth Season", "3rd Stage", "Show OVA", "Show (OVA)", "Show SP01", "Show S00E01",
		"Show - 01", "Hen II", "Chapter III", "show.ii.part", "VINLAND SAGA SEASON 2",
	}
	for _, v := range values {
		assert.Equal(t, comparison.ValueContainsSeason(v), valueContainsSeason(v), "valueContainsSeason(%q)", v)
		assert.Equal(t, comparison.ValueContainsSpecial(v), valueContainsSpecial(v), "valueContainsSpecial(%q)", v)
		assert.Equal(t, comparison.ExtractSeasonNumber(v), extractSeasonNumber(v), "extractSeasonNumber(%q)", v)
	}
}
