package trackprobe

// Characterization test of the track probe's language and codec rules (refactor step S-14, PR 2
// of the grouped refactor): what the language parser, the codec tables and the summaries answer
// today for a fixed list of inputs. The probe moves into the releases module without changing;
// this golden file must pass the same before and after. Regenerate only on purpose:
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

func TestCharacterizationLanguageAndCodecRules(t *testing.T) {
	var out bytes.Buffer
	langs := NewLanguages()
	values := []string{"", "und", "spa", "es-419", "es_MX", "Español", "castellano", "LATINO", "eng", "en-US",
		"jpn", "ja", "japanese", "pt-BR", "brazilian", "fre", "ger", "ita", "chi", "zh-Hant", "kor", "rus", "ara",
		"pol", "tur", "ind", "tha", "vie", "hin", "dut", "may", "ukr", "heb", "klingon", "mul", "zxx"}
	for _, v := range values {
		key := langs.Normalize(v)
		name, ok := langs.LanguageName(key)
		fmt.Fprintf(&out, "%q -> %q code3=%q name=%q,%v\n", v, key, langs.Code3(key), name, ok)
	}
	for _, list := range []string{"spa, es, spanish", "eng,jpn, en", " , und, latino, pt-br", "es-419,es-ES,ita"} {
		fmt.Fprintf(&out, "ParseList(%q) = %v\n", list, langs.ParseList(list))
	}
	for _, n := range []string{"Spanish (Latin America)", "Español [Castellano]", "English Signs & Songs",
		"Bahasa Indonesia", "Latin American Spanish", "Full Subs", "Português (Brasil)", "Deutsch", "it de lat"} {
		fmt.Fprintf(&out, "LanguagesInName(%q) = %v\n", n, langs.LanguagesInName(n))
	}
	for _, tl := range [][3]string{{"eng", "", ""}, {"eng", "es-419", "Latino"}, {"spa", "", "English Subs"},
		{"", "", "Spanish (Latin America)"}, {"und", "pt-BR", ""}} {
		fmt.Fprintf(&out, "TrackLanguages(%q, %q, %q) = %v\n", tl[0], tl[1], tl[2], langs.TrackLanguages(tl[0], tl[1], tl[2]))
	}
	codecs := []string{"S_TEXT/ASS", "S_ASS", "S_TEXT/SSA", "S_TEXT/UTF8", "S_TEXT/WEBVTT", "D_WEBVTT/SUBTITLES",
		"S_HDMV/PGS", "S_VOBSUB", "S_DVBSUB", "S_HDMV/TEXTST", "S_TEXT/USF", "S_IMAGE/BMP", "A_AAC", "A_OPUS", "", "S_UNKNOWN"}
	var tracks []Track
	for i, c := range codecs {
		fmt.Fprintf(&out, "codec %q: kind=%q label=%q directPlay=%v\n", c, SubtitleKind(c), CodecLabel(c), DirectPlayText(c))
		tr := Track{Languages: []string{langs.Normalize(values[2+i%20])}, CodecID: c, Kind: SubtitleKind(c), Number: uint64(i + 1)}
		fmt.Fprintf(&out, "  TrackLanguage=%q\n", TrackLanguage(tr))
		tracks = append(tracks, tr)
	}
	fmt.Fprintf(&out, "CodecSummary = %q\n", CodecSummary(tracks))
	fmt.Fprintf(&out, "LanguageSummary = %q\n", LanguageSummary(tracks))
	fmt.Fprintf(&out, "CodecSummary(nil) = %q LanguageSummary(nil) = %q\n", CodecSummary(nil), LanguageSummary(nil))
	fmt.Fprintf(&out, "Key = %q\n", Key("torbox", "ABCDEF", "Show/Show - 01.mkv"))

	path := filepath.Join("testdata", "language_codec_characterization.golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, out.Bytes(), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, strings.TrimSpace(string(want)), strings.TrimSpace(out.String()), "the rules changed (golden file %s)", path)
}
