package autoselect

// Regression tests for issue #44: the "has <lang> subs" decision and its log
// must follow the probed tracks, rank the preferred languages in order and
// count only subtitles the TV can show in direct play (text, not PGS).

import (
	"context"
	"regexp"
	"strings"
	"testing"

	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/releases/application/trackprobe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubLinker hands out a fake link per info hash; stubProbe answers it without
// any network.
type stubLinker struct{ calls []string }

func (l *stubLinker) CachedFileLink(_ context.Context, opts debrid.CachedFileLinkOptions) (*debrid.CachedFileLink, error) {
	l.calls = append(l.calls, opts.InfoHash)
	return &debrid.CachedFileLink{URL: "stub://" + opts.InfoHash}, nil
}

func stubProbe(tracks map[string]*trackprobe.Tracks) func(context.Context, string) (*trackprobe.Tracks, error) {
	return func(_ context.Context, link string) (*trackprobe.Tracks, error) {
		tr, ok := tracks[strings.TrimPrefix(link, "stub://")]
		if !ok {
			return &trackprobe.Tracks{}, nil
		}
		return tr, nil
	}
}

// The preference of the profile in issue #44.
const issue44Subs = "es-419, spa, es, spanish, eng, en, english"

var issue44Pref = NewTrackPreference(issue44Subs, "jpn, jp, ja, japanese", "")

// sub builds a subtitle track the way a probe does (languages from the tags
// and the name, kind from the CodecID).
func sub(language, ietf, name, codec string, forced bool) trackprobe.Track {
	return trackprobe.Track{
		Languages: (*trackprobe.Languages)(nil).TrackLanguages(language, ietf, name),
		Name:      name,
		Forced:    forced,
		CodecID:   codec,
		Kind:      trackprobe.SubtitleKind(codec),
	}
}

func audio(language string) trackprobe.Track {
	return trackprobe.Track{Languages: (*trackprobe.Languages)(nil).TrackLanguages(language, "", ""), CodecID: "A_AAC"}
}

func subs(tracks ...trackprobe.Track) *trackprobe.Tracks {
	return &trackprobe.Tracks{Audio: []trackprobe.Track{audio("jpn")}, Subtitles: tracks}
}

// fateZeroS01E14 is the probed track set of the release in issue #44
// (`tracks="en:ass, en:pgs, en:ass(forced), en:pgs"`).
func fateZeroS01E14() *trackprobe.Tracks {
	return &trackprobe.Tracks{
		Audio: []trackprobe.Track{audio("jpn"), audio("eng")},
		Subtitles: []trackprobe.Track{
			sub("eng", "", "Full Subtitles [Okay-Subs]", "S_TEXT/ASS", false),
			sub("eng", "", "Full Subtitles [UKBD PGS]", "S_HDMV/PGS", false),
			sub("eng", "", "Signs/Songs [Okay-Subs]", "S_TEXT/ASS", true),
			sub("eng", "", "Signs/Songs [UKBD PGS]", "S_HDMV/PGS", false),
		},
	}
}

var (
	esASS     = sub("spa", "es-419", "Spanish (Latin America)", "S_TEXT/ASS", false)
	esSRT     = sub("spa", "es-ES", "", "S_TEXT/UTF8", false)
	esPGS     = sub("spa", "", "Spanish", "S_HDMV/PGS", false)
	esVobSub  = sub("spa", "", "", "S_VOBSUB", false)
	esForced  = sub("spa", "", "Forced", "S_TEXT/ASS", true)
	esSigns   = sub("spa", "", "Signs & Songs", "S_TEXT/ASS", false)
	enASS     = sub("eng", "", "English", "S_TEXT/ASS", false)
	enWebVTT  = sub("eng", "", "", "S_TEXT/WEBVTT", false)
	frASS     = sub("fre", "", "", "S_TEXT/ASS", false)
	issueName = "Fate.Zero.2011.S01E14.1080p.BluRay.Opus2.0.H.265-LYS1TH3A.mkv"
)

func TestPreferTracks_LanguageDecision(t *testing.T) {
	names := map[string]string{
		"aaa": issueName,
		"bbb": "Fate.Zero.S01E14.1080p.WEB-DL.AAC.2.0.x264-Sneeding.mkv",
		"ccc": "[bonkai77] Fate Zero - 1x14 - The Mion River Battle [1080p][x265].mkv",
	}
	tests := []struct {
		name   string
		subs   string // subtitle preference (default: issue44Subs)
		audio  string // audio preference (default: Japanese)
		topN   int
		extra  int // ExtraCandidates (0: default, -1: off)
		tracks map[string]*trackprobe.Tracks
		want   string   // picked info hash
		calls  []string // probed info hashes, in order
		log    string   // decision log line (after "autoselect: ")
	}{
		{
			name:   "issue 44: English ASS/PGS only, Spanish on a lower candidate",
			tracks: map[string]*trackprobe.Tracks{"aaa": fateZeroS01E14(), "bbb": subs(enASS), "ccc": subs(enASS, esASS)},
			want:   "ccc",
			calls:  []string{"aaa", "bbb", "ccc"},
			log:    "Picked " + names["ccc"] + " (has spa subs) over " + issueName + " (eng only)",
		},
		{
			name:   "issue 44: no candidate has Spanish, keeps the choice and says so",
			tracks: map[string]*trackprobe.Tracks{"aaa": fateZeroS01E14(), "bbb": subs(enASS), "ccc": subs()},
			want:   "aaa",
			calls:  []string{"aaa", "bbb", "ccc"},
			log:    "No checked candidate has spa subs (3 checked), keeping " + issueName + " (eng only)",
		},
		{
			name:   "Spanish ASS on the choice is kept without probing more",
			tracks: map[string]*trackprobe.Tracks{"aaa": subs(enASS, esASS), "bbb": subs(esASS)},
			want:   "aaa",
			calls:  []string{"aaa"},
			log:    "Kept " + issueName + " (has spa subs)",
		},
		{
			name:   "Spanish SRT counts like ASS",
			tracks: map[string]*trackprobe.Tracks{"aaa": subs(esSRT)},
			want:   "aaa",
			calls:  []string{"aaa"},
			log:    "Kept " + issueName + " (has spa subs)",
		},
		{
			name:   "Spanish PGS only does not count, text Spanish below wins",
			tracks: map[string]*trackprobe.Tracks{"aaa": subs(enASS, esPGS), "bbb": subs(esASS)},
			want:   "bbb",
			calls:  []string{"aaa", "bbb"},
			log:    "Picked " + names["bbb"] + " (has spa subs) over " + issueName + " (eng, spa(pgs) only)",
		},
		{
			name:   "Spanish images only everywhere: English text is what counts",
			tracks: map[string]*trackprobe.Tracks{"aaa": subs(esPGS), "bbb": subs(esVobSub, enWebVTT), "ccc": subs(esPGS)},
			want:   "bbb",
			calls:  []string{"aaa", "bbb", "ccc"},
			log:    "Picked " + names["bbb"] + " (has eng subs) over " + issueName + " (spa(pgs) only); no checked candidate has spa subs (3 checked)",
		},
		{
			name:   "forced Spanish only does not count",
			tracks: map[string]*trackprobe.Tracks{"aaa": subs(esForced), "bbb": subs(esASS)},
			want:   "bbb",
			calls:  []string{"aaa", "bbb"},
			log:    "Picked " + names["bbb"] + " (has spa subs) over " + issueName + " (spa(forced) only)",
		},
		{
			name:   "Signs & Songs Spanish only does not count",
			tracks: map[string]*trackprobe.Tracks{"aaa": subs(esSigns, enASS), "bbb": subs(enASS), "ccc": subs(frASS)},
			want:   "aaa",
			calls:  []string{"aaa", "bbb", "ccc"},
			log:    "No checked candidate has spa subs (3 checked), keeping " + issueName + " (spa(signs), eng only)",
		},
		{
			name:   "English is a later preference: it does not beat Spanish nor stop the search",
			tracks: map[string]*trackprobe.Tracks{"aaa": subs(enASS), "bbb": subs(enASS, frASS), "ccc": subs(esSRT)},
			want:   "ccc",
			calls:  []string{"aaa", "bbb", "ccc"},
			log:    "Picked " + names["ccc"] + " (has spa subs) over " + issueName + " (eng only)",
		},
		{
			name:   "English-first preference keeps English",
			subs:   "eng, spa",
			tracks: map[string]*trackprobe.Tracks{"aaa": subs(enASS), "bbb": subs(esASS)},
			want:   "aaa",
			calls:  []string{"aaa"},
			log:    "Kept " + issueName + " (has eng subs)",
		},
		{
			name:   "es-419 preference accepts an es-ES track (regions are not told apart)",
			subs:   "es-419",
			tracks: map[string]*trackprobe.Tracks{"aaa": subs(esSRT)},
			want:   "aaa",
			calls:  []string{"aaa"},
			log:    "Kept " + issueName + " (has spa subs)",
		},
		{
			name:   "TopN still limits the search (extension off)",
			topN:   2,
			extra:  -1,
			tracks: map[string]*trackprobe.Tracks{"aaa": fateZeroS01E14(), "bbb": subs(enASS), "ccc": subs(esASS)},
			want:   "aaa",
			calls:  []string{"aaa", "bbb"},
			log:    "No checked candidate has spa subs (2 checked), keeping " + issueName + " (eng only)",
		},
		{
			name:   "#54: no Spanish after TopN, the extension checks one more and finds it",
			topN:   2,
			tracks: map[string]*trackprobe.Tracks{"aaa": fateZeroS01E14(), "bbb": subs(enASS), "ccc": subs(esASS)},
			want:   "ccc",
			calls:  []string{"aaa", "bbb", "ccc"},
			log:    "Picked " + names["ccc"] + " (has spa subs) over " + issueName + " (eng only)",
		},
		{
			name:   "dub languages are ranked too",
			audio:  "spa, eng, jpn",
			tracks: map[string]*trackprobe.Tracks{"aaa": {Audio: []trackprobe.Track{audio("eng")}}, "bbb": {Audio: []trackprobe.Track{audio("spa")}}},
			want:   "bbb",
			calls:  []string{"aaa", "bbb"},
			log:    "Picked " + names["bbb"] + " (has spa dub) over " + issueName + " (no subs)",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			subsPref, audioPref := tc.subs, tc.audio
			if subsPref == "" {
				subsPref = issue44Subs
			}
			if audioPref == "" {
				audioPref = "jpn"
			}
			pref := NewTrackPreference(subsPref, audioPref, "")
			pf := newProbeFixture([2]string{"aaa", names["aaa"]}, [2]string{"bbb", names["bbb"]}, [2]string{"ccc", names["ccc"]})
			linker := &stubLinker{}
			o := pf.options(linker, pref)
			o.Probe = stubProbe(tc.tracks)
			if tc.topN > 0 {
				o.TopN = tc.topN
			}
			o.ExtraCandidates = tc.extra
			s, logs := newLoggedAutoSelect()

			res := pf.run(s, o)
			require.NotNil(t, res)
			assert.Equal(t, tc.want, res.OriginalTorrent.InfoHash)
			assert.Equal(t, tc.calls, linker.calls)
			out := logs.String()
			assert.Contains(t, out, `"autoselect: `+tc.log+`"`)
			assertLogMatchesTracks(t, out, pref, tc.tracks[res.OriginalTorrent.InfoHash])
		})
	}
}

var hasLangRe = regexp.MustCompile(`autoselect: (?:Kept|Picked) .*? \(has ([a-z]+) (subs|dub)\)`)

// assertLogMatchesTracks checks that a "has <lang> subs/dub" in the decision
// log is backed by the chosen file's tracks.
func assertLogMatchesTracks(t *testing.T, out string, pref TrackPreference, tr *trackprobe.Tracks) {
	t.Helper()
	m := hasLangRe.FindStringSubmatch(out)
	if m == nil {
		return
	}
	require.NotNil(t, tr)
	found := false
	if m[2] == "dub" {
		for _, a := range tr.Audio {
			for _, l := range a.Languages {
				found = found || (*trackprobe.Languages)(nil).Code3(l) == m[1]
			}
		}
	} else {
		for _, s := range tr.Subtitles {
			if !pref.usableSubtitle(s, tr.CodecsUnknown) {
				continue
			}
			for _, l := range s.Languages {
				found = found || (*trackprobe.Languages)(nil).Code3(l) == m[1]
			}
		}
	}
	assert.True(t, found, "the log says %q but the chosen file has no such track", m[0])
}

func TestTrackPreference_Languages(t *testing.T) {
	p := issue44Pref
	assert.Equal(t, []string{"es", "en"}, p.Subtitles, "English is its own, later preference, not folded into Spanish")
	assert.Equal(t, []string{"es"}, NewTrackPreference("es-419", "", "").Subtitles)
	assert.Equal(t, []string{"es"}, NewTrackPreference("es-ES, spa, Español", "", "").Subtitles)

	for _, tc := range []struct{ language, ietf, name, want string }{
		{"spa", "", "", "es"},
		{"spa", "es-419", "", "es"},
		{"spa", "es-ES", "", "es"},
		{"und", "", "Spanish (Latin America)", "es"},
		{"eng", "", "", "en"},
	} {
		assert.Equal(t, []string{tc.want}, (*trackprobe.Languages)(nil).TrackLanguages(tc.language, tc.ietf, tc.name), "%+v", tc)
	}
}

func TestTrackPreference_Score(t *testing.T) {
	p := issue44Pref
	top := p.top()
	assert.Equal(t, "spa subs", top.label(nil))

	es := p.score(subs(esASS))
	en := p.score(fateZeroS01E14())
	none := p.score(subs(frASS))
	assert.Equal(t, top.value, es.value)
	assert.Equal(t, "eng subs", en.label(nil), "the label is what was found")
	assert.Greater(t, es.value, en.value)
	assert.Greater(t, en.value, none.value)
	assert.Zero(t, none.value)
	assert.Equal(t, -1, p.score(&trackprobe.Tracks{NotMatroska: true}).value)
	assert.Equal(t, en.value, p.score(subs(esPGS, enASS)).value, "PGS Spanish adds nothing")

	// v1 cache entries have no codec: every full track counts, as before.
	v1 := &trackprobe.Tracks{CodecsUnknown: true, Subtitles: []trackprobe.Track{{Languages: []string{"es"}}}}
	assert.Equal(t, top.value, p.score(v1).value)
	v1.Subtitles[0].Forced = true
	assert.Zero(t, p.score(v1).value, "forced still doesn't count in v1 entries")
	// A v2 track whose codec can't be shown does not count.
	assert.Zero(t, p.score(subs(trackprobe.Track{Languages: []string{"es"}, CodecID: "S_KATE"})).value)
}

// v1 cache entries (no codecs) of the issue's case: decided on languages only,
// with nothing probed again.
func TestPreferTracks_V1EntriesLanguageDecision(t *testing.T) {
	cache := trackprobe.NewCache(t.TempDir(), 0)
	v1 := map[string]*trackprobe.Tracks{
		// The issue's file as a v1 entry: English only (the PGS tracks have no codec).
		"aaa": {CodecsUnknown: true, Subtitles: []trackprobe.Track{{Languages: []string{"en"}, Name: "Full Subtitles [UKBD PGS]"}, {Languages: []string{"en"}, Forced: true}}},
		// Spanish without codec: counts, as before codecs were recorded.
		"bbb": {CodecsUnknown: true, Subtitles: []trackprobe.Track{{Languages: []string{"es"}, Name: "Spanish"}}},
	}
	for hash, tr := range v1 {
		require.NoError(t, cache.Put(trackprobe.Key("fake", hash, "/"+hash+"/ep01.mkv"), tr))
	}
	pf := newProbeFixture([2]string{"aaa", issueName}, [2]string{"bbb", "Fate.Zero.S01E14.1080p.WEB-DL.AAC.2.0.x264-Sneeding.mkv"})
	linker := &stubLinker{}
	o := pf.options(linker, issue44Pref)
	o.Cache = cache
	o.Probe = stubProbe(nil)
	s, logs := newLoggedAutoSelect()

	res := pf.run(s, o)
	assert.Equal(t, "bbb", res.OriginalTorrent.InfoHash)
	assert.Empty(t, linker.calls, "cache hits: nothing probed")
	assert.Contains(t, logs.String(), "Picked Fate.Zero.S01E14.1080p.WEB-DL.AAC.2.0.x264-Sneeding.mkv (has spa subs) over "+issueName+" (eng only)")
}
