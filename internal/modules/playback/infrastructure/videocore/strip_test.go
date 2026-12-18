package videocore

import (
	"math/rand"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

// stripDelimited replaced the package-level regular expressions of the InSight panel and the
// translator (S-15 (c)): it must clean subtitles exactly as they did.
func TestStripDelimitedMatchesTheRegularExpressions(t *testing.T) {
	braces := regexp.MustCompile(`\{.*?\}`)
	tags := regexp.MustCompile(`<.*?>`)
	cases := []string{
		"", "plain", "{\\an8}Hello", "a{b}c{d}e", "{unclosed", "closed}", "{a\nb}c", "{}", "{{x}}",
		"<i>Hi</i> there", "<b\n>x", "{\\i1}<i>both</i>{\\i0}", "日本{\\pos(1,2)}語", "x{\r}y", "{a}{b\n}{c}",
		"\xff{\xfe}\xfd", "<<a>>", "{<a}>",
	}
	r := rand.New(rand.NewSource(1))
	alphabet := []byte("ab{}<>\n\\ \xff")
	for i := 0; i < 2000; i++ {
		b := make([]byte, r.Intn(24))
		for j := range b {
			b[j] = alphabet[r.Intn(len(alphabet))]
		}
		cases = append(cases, string(b))
	}
	for _, in := range cases {
		require.Equal(t, braces.ReplaceAllString(in, ""), stripDelimited(in, '{', '}'), "braces %q", in)
		require.Equal(t, tags.ReplaceAllString(in, ""), stripDelimited(in, '<', '>'), "tags %q", in)
	}
}
