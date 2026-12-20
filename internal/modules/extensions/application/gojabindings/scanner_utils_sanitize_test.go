package goja_bindings

import (
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
)

// oldSanitizeForSearch is sanitizeForSearch as it was before refactor S-18b (c), with its two
// package-level regular expressions.
func oldSanitizeForSearch(s string) string {
	searchSyntaxChars := regexp.MustCompile(`[()[\]{}|"'~*?\\^!]`)
	multiSpaceRegex := regexp.MustCompile(`\s{2,}`)
	s = searchSyntaxChars.ReplaceAllString(s, " ")
	s = multiSpaceRegex.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// Verifies that the loops that replaced the regular expressions give the same result for random
// strings made of the characters that matter (syntax characters, every kind of space, multi-byte
// characters and invalid UTF-8).
func TestSanitizeForSearchMatchesTheOldPatterns(t *testing.T) {
	pieces := []string{
		"a", "Z", "0", " ", "\t", "\n", "\r", "\f", "\v", " ", "　", " ",
		"(", ")", "[", "]", "{", "}", "|", `"`, "'", "~", "*", "?", `\`, "^", "!", ":", "-", "/",
		"日", "é", "\xff", "\xe6\x97", "\x80",
	}
	rng := rand.New(rand.NewPCG(18, 3))
	for i := 0; i < 20000; i++ {
		var b strings.Builder
		for n := rng.IntN(12); n > 0; n-- {
			b.WriteString(pieces[rng.IntN(len(pieces))])
		}
		in := b.String()
		if got, want := sanitizeForSearch(in), oldSanitizeForSearch(in); got != want {
			t.Fatalf("sanitizeForSearch(%q) = %q, the old patterns gave %q", in, got, want)
		}
	}
}

func FuzzSanitizeForSearchMatchesTheOldPatterns(f *testing.F) {
	f.Add("Re:Zero (Season 2) [BD]")
	f.Add("two\t\tTabs \v\v x")
	f.Add("\xff  (\xe6")
	f.Fuzz(func(t *testing.T, in string) {
		if got, want := sanitizeForSearch(in), oldSanitizeForSearch(in); got != want {
			t.Fatalf("sanitizeForSearch(%q) = %q, the old patterns gave %q", in, got, want)
		}
	})
}
