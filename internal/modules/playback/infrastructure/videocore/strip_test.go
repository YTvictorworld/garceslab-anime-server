package videocore

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"time"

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
	for i := 0; i < 3000; i++ {
		n := r.Intn(24)
		if i >= 2000 {
			n = r.Intn(400) // longer lines: several opens, closes and line breaks in one string
		}
		b := make([]byte, n)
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

// A line of many opens without a close (a broken or hostile subtitle) is scanned once: each open
// used to search to the end of the line again, so 200k of them took seconds.
func TestStripDelimitedIsLinearOnUnclosedOpens(t *testing.T) {
	in := strings.Repeat("{", 200_000)
	start := time.Now()
	out := stripDelimited(in, '{', '}')
	elapsed := time.Since(start)
	require.Equal(t, in, out)
	require.Less(t, elapsed, 100*time.Millisecond, "200k unclosed opens took %s", elapsed)

	// The same with line breaks between them, and one close at the very end.
	in = strings.Repeat("{{{{\n", 50_000) + "{x}"
	start = time.Now()
	out = stripDelimited(in, '{', '}')
	elapsed = time.Since(start)
	require.Equal(t, strings.Repeat("{{{{\n", 50_000), out)
	require.Less(t, elapsed, 100*time.Millisecond, "250k opens on short lines took %s", elapsed)
}

func BenchmarkStripDelimitedUnclosedOpens(b *testing.B) {
	in := strings.Repeat("{", 200_000)
	for b.Loop() {
		stripDelimited(in, '{', '}')
	}
}
