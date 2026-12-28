package autoselect

// Tests for #54: subtitle-language hints from release names, uncached
// releases with the preferred language (the profile's "start instantly" /
// "wait for the release with my language"), and the smarter probe (per
// candidate limit, extension while nothing has the first preferred language).

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"seanime/internal/modules/catalog/contracts/anime"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/releases/application/trackprobe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSubtitleHints(t *testing.T) {
	rules := NewNameRules(nil)
	tests := []struct {
		name string
		want []string
	}{
		// Positives
		{"[kotopi] Nia Liston: The Merciless Maiden - 08 (WEB 1080p) (sub. español) | Kyouran Reijou Nia Liston", []string{"es"}},
		{"[kotopi] Show - 03 (WEB 1080p) (sub español)", []string{"es"}},
		{"[Group] Show - 03 [1080p] [Subs Español]", []string{"es"}},
		{"[Group] Show - 03 [1080p] [Spanish Subs]", []string{"es"}},
		{"[Group] Show - 03 [1080p][Español]", []string{"es"}},
		{"[Group] Show - 03 [1080p][Spanish]", []string{"es"}},
		{"[Group] Show - 03 [1080p][ESP]", []string{"es"}},
		{"[Group] Show - 03 [1080p][Latino]", []string{"es"}},
		{"[Group] Show - 03 [1080p][LAT]", []string{"es"}},
		{"[Group] Show - 03 [1080p][CAST]", []string{"es"}},
		{"[Group] Show - 03 [1080p][Castellano]", []string{"es"}},
		{"Show.S01E03.1080p.WEB-DL.es-419.mkv", []string{"es"}},
		{"Show 03 VOSE 1080p", []string{"es"}},
		{"Show.S01E03.1080p.WEB.H264.SPANISH.mkv", []string{"es"}},
		{"[Group] Show - 03 [1080p][ENG SUB]", []string{"en"}},
		{"Show.S01E09.1080p.HIDIVE.WEB-DL.JPN.AAC2.0.H.264.ESub-ToonsHub.mkv", []string{"en"}},
		{"[Group] Show - 03 [1080p] VOSTFR", []string{"fr"}},
		{"[Group] Show - 03 [1080p] (sub. português)", []string{"pt"}},

		// Negatives
		{"[SubsPlease] Show - 03 (1080p) [ABCD1234].mkv", nil},
		{"Nia.Liston.The.Merciless.Maiden.S01E09.1080p.AMZN.WEB-DL.JPN.AAC2.0.H.264.MSubs-ToonsHub.mkv", nil},
		{"[Erai-raws] Show - 03 [1080p][MultiSub]", nil},
		{"[Erai-raws] Show - 03 [1080p][Multi-Subs][SPA]", nil},
		{"[Group] Show - 03 [1080p][Multiple Subtitle]", nil},
		{"Latino Heat - 03 [1080p]", nil},                      // "Latino" in the title
		{"Spanish Princess - 03 [1080p]", nil},                 // "Spanish" in the title
		{"[Group] Espada Show - 03 [1080p][ESPN]", nil},        // ESP inside other words
		{"[Group] Castle Show - 03 [1080p]", nil},              // CAST inside another word
		{"[Group] Show - 03 [1080p][Dual Audio][Latino]", nil}, // audio, not subtitles
		{"Show.S01E03.1080p.WEB-DL.Latino.Dub.mkv", nil},
		{"[Group] Show - 03 [1080p][JPN]", nil},
		{"Nia.Liston.The.Merciless.Maiden.S01E09.The.Restless.Summer.Break.1080p.ADN.WEB-DL.AAC2.0.H.264-VARYG.mkv", nil},
		{"", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, rules.SubtitleHints(tc.name))
		})
	}
}

func TestTrackPreference_HintScore(t *testing.T) {
	rules := NewNameRules(nil)
	p := issue44Pref // Spanish, then English
	es := p.hintScore(rules, "[kotopi] Show - 09 (WEB 1080p) (sub. español)")
	assert.Equal(t, p.top().value, es.value)
	assert.True(t, es.hinted)
	assert.Equal(t, "spa subs by name", es.label(nil))
	en := p.hintScore(rules, "[Group] Show - 09 [1080p][ENG SUB]")
	assert.Greater(t, es.value, en.value)
	assert.Greater(t, en.value, 0)
	assert.Zero(t, p.hintScore(rules, "[Group] Show - 09 [1080p] VOSTFR").value, "not a preferred language")
	assert.Zero(t, TrackPreference{}.hintScore(rules, "[kotopi] Show - 09 (sub. español)").value, "no preference, no hint")
}

// Ranking: a hint moves a release up past releases without one, never past a
// better resolution, and nothing changes without a preference.
func TestFilterAndSort_HintedReleaseMovesUp(t *testing.T) {
	profile := &anime.AutoSelectProfile{Resolutions: []string{"1080p", "720p"}, ReleaseGroups: []string{"VARYG"}}
	mk := func(name string) *hibiketorrent.AnimeTorrent {
		return &hibiketorrent.AnimeTorrent{Name: name, InfoHash: name, Provider: "fake"}
	}
	varyg := mk("Show.S01E09.1080p.ADN.WEB-DL.AAC2.0.H.264-VARYG.mkv")
	kotopi := mk("[kotopi] Show - 09 (WEB 1080p) (sub. español)")
	kotopi720 := mk("[kotopi] Show - 09 (WEB 720p) (sub. español)")
	other := mk("[Other] Show - 09 (1080p)")
	names := func(ts []*hibiketorrent.AnimeTorrent) []string {
		var out []string
		for _, t := range ts {
			out = append(out, t.Name)
		}
		return out
	}
	s, _ := newLoggedAutoSelect()

	in := []*hibiketorrent.AnimeTorrent{varyg, other, kotopi720, kotopi}
	plain := s.filterAndSort(context.Background(), in, profile, nil)
	assert.Equal(t, names([]*hibiketorrent.AnimeTorrent{varyg, other, kotopi, kotopi720}), names(plain), "no preference: as before")

	ctx := context.WithValue(context.Background(), hintLanguagesKey, issue44Pref.Subtitles)
	hinted := s.filterAndSort(ctx, in, profile, nil)
	assert.Equal(t, names([]*hibiketorrent.AnimeTorrent{kotopi, varyg, other, kotopi720}), names(hinted),
		"the 1080p Spanish release goes first; the 720p one stays below every 1080p release")
}

// stubLinker with a delay per info hash and safe for the per-candidate limit.
type slowLinker struct {
	mu    sync.Mutex
	calls []string
	keep  map[string]bool
}

func (l *slowLinker) CachedFileLink(_ context.Context, opts debrid.CachedFileLinkOptions) (*debrid.CachedFileLink, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, opts.InfoHash)
	hash := opts.InfoHash
	return &debrid.CachedFileLink{URL: "stub://" + hash, Release: func(keep bool) {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.keep == nil {
			l.keep = map[string]bool{}
		}
		l.keep[hash] = keep
	}}, nil
}

func (l *slowLinker) Calls() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.calls...)
}

// hangingProbe answers from tracks, except for the hashes in slow, which
// never answer (a file host that hangs).
func hangingProbe(tracks map[string]*trackprobe.Tracks, slow ...string) func(context.Context, string) (*trackprobe.Tracks, error) {
	return func(ctx context.Context, link string) (*trackprobe.Tracks, error) {
		hash := strings.TrimPrefix(link, "stub://")
		for _, h := range slow {
			if h == hash {
				<-ctx.Done()
				return nil, ctx.Err()
			}
		}
		if tr, ok := tracks[hash]; ok {
			return tr, nil
		}
		return &trackprobe.Tracks{}, nil
	}
}

// The production case of #54: Nia Liston ep 9 (AniList 206949), in the order
// auto-select ranked it (cached VARYG first, then the uncached releases, then
// the lower-scored cached ToonsHub ones), with kotopi's Spanish release added
// as it will appear when it's new and not cached yet.
const (
	ep9VARYG  = "Nia.Liston.The.Merciless.Maiden.S01E09.The.Restless.Summer.Break.1080p.ADN.WEB-DL.AAC2.0.H.264-VARYG.mkv"
	ep9Kotopi = "[kotopi] Nia Liston: The Merciless Maiden - 09 (WEB 1080p) (sub. español) | Kyouran Reijou Nia Liston"
	ep9BILI   = "Nia.Liston.The.Merciless.Maiden.S01E09.Restless.Summer.Break.1080p.BILI.WEB-DL.JPN.AAC2.0.H.265.MSubs-ToonsHub.mkv"
	ep9AMZN   = "Nia.Liston.The.Merciless.Maiden.S01E09.1080p.AMZN.WEB-DL.JPN.AAC2.0.H.264.MSubs-ToonsHub.mkv"
	ep9HIDIVE = "Nia.Liston.The.Merciless.Maiden.S01E09.The.Restless.Summer.Break.1080p.HIDIVE.WEB-DL.JPN.AAC2.0.H.264.ESub-ToonsHub.mkv"
)

func ep9Tracks() map[string]*trackprobe.Tracks {
	srt := func(l string) trackprobe.Track { return sub(l, "", "", "S_TEXT/UTF8", false) }
	ass := func(l string) trackprobe.Track { return sub(l, "", "", "S_TEXT/ASS", false) }
	return map[string]*trackprobe.Tracks{
		// The tracks the production log shows.
		"varyg":  subs(ass("eng"), srt("eng"), srt("ger"), srt("fre"), ass("ind"), srt("pol"), ass("tha"), ass("chi"), ass("chi")),
		"bili":   subs(srt("eng"), ass("chi"), ass("chi"), ass("ind"), ass("tha")),
		"amzn":   subs(ass("eng"), srt("eng"), ass("chi"), ass("chi"), srt("fre"), srt("ger"), ass("ind"), srt("pol"), ass("tha")),
		"hidive": subs(ass("eng")),
		"kotopi": subs(ass("spa")),
	}
}

func ep9Fixture(kotopiCached bool) *probeFixture {
	pf := newProbeFixture(
		[2]string{"varyg", ep9VARYG},
		[2]string{"kotopi", ep9Kotopi},
		[2]string{"bili", ep9BILI},
		[2]string{"amzn", ep9AMZN},
		[2]string{"hidive", ep9HIDIVE},
	)
	pf.cached["kotopi"] = kotopiCached
	return pf
}

func TestPreferTracks_Ep9Regression(t *testing.T) {
	for _, wait := range []bool{false, true} {
		t.Run(map[bool]string{false: "start instantly (default)", true: "wait for my language"}[wait], func(t *testing.T) {
			pf := ep9Fixture(false)
			linker := &slowLinker{}
			o := pf.options(linker, issue44Pref)
			o.ProviderID = "torbox"
			o.PerCandidate = 150 * time.Millisecond
			o.Budget = 2 * time.Second
			o.WaitForLanguage = wait
			o.Probe = hangingProbe(ep9Tracks(), "amzn") // AMZN's file host hangs, as in production
			var notes []string
			o.OnProgress = func(d string) { notes = append(notes, d) }
			s, logs := newLoggedAutoSelect()

			start := time.Now()
			res := pf.run(s, o)
			elapsed := time.Since(start)
			out := logs.String()

			require.NotNil(t, res)
			assert.Equal(t, []string{"varyg", "hidive", "bili", "amzn"}, linker.Calls(),
				"every cached candidate is checked (HIDIVE's \"ESub\" hints at English, a preferred language, so it goes first); "+
					"the slow AMZN host doesn't end the search; uncached kotopi is never probed")
			assert.Less(t, elapsed, time.Second, "the slow host only costs its own limit")
			assert.Contains(t, out, `"timedOut":1`)
			assert.Contains(t, out, ep9AMZN+": timed out")
			assert.Contains(t, out, ep9Kotopi+": spa subs by name, not cached")
			assert.NotContains(t, out, "stub://", "no links in the logs")

			if !wait {
				assert.Equal(t, "varyg", res.OriginalTorrent.InfoHash)
				assert.Nil(t, res.Fallback)
				assert.Contains(t, out, `autoselect: Spanish release \"`+ep9Kotopi+`\" isn't ready on the debrid service (not cached); started \"`+ep9VARYG+`\" with English subtitles instead (profile order: spa > eng)`)
				assert.Contains(t, notes, "Spanish not ready yet, playing with English")
				assert.True(t, linker.keep["varyg"], "the pick's probe link is kept")
			} else {
				assert.Equal(t, "kotopi", res.OriginalTorrent.InfoHash)
				require.NotNil(t, res.Fallback)
				assert.Equal(t, "varyg", res.Fallback.OriginalTorrent.InfoHash)
				assert.Equal(t, "Spanish", res.WaitLanguage)
				assert.Contains(t, out, `Spanish release \"`+ep9Kotopi+`\" isn't ready on the debrid service (not cached); waiting for it, falls back to \"`+ep9VARYG+`\"`)
				assert.False(t, linker.keep["varyg"], "the fallback's probe link is released (it's added again if needed)")
			}
		})
	}
}

// Uncached kotopi vs cached VARYG without Spanish, both settings; a cached
// release with Spanish wins as before; nothing preferred anywhere keeps the
// name-based choice without a language reason.
func TestPreferTracks_UncachedLanguageSetting(t *testing.T) {
	tracks := ep9Tracks()
	tests := []struct {
		name       string
		entries    [][2]string
		uncached   []string
		tracks     map[string]*trackprobe.Tracks
		wait       bool
		want       string
		fallback   string // "" = none
		logHas     string
		logHasNot  string
		probeCalls []string
	}{
		{
			name:       "start instantly: the best cached English release starts, the reason is logged",
			entries:    [][2]string{{"varyg", ep9VARYG}, {"kotopi", ep9Kotopi}, {"hidive", ep9HIDIVE}},
			uncached:   []string{"kotopi"},
			tracks:     tracks,
			want:       "varyg",
			logHas:     `isn't ready on the debrid service (not cached); started \"` + ep9VARYG + `\" with English subtitles instead (profile order: spa > eng)`,
			probeCalls: []string{"varyg", "hidive"},
		},
		{
			name:       "wait: the uncached Spanish release is picked, the cached one is the fallback",
			entries:    [][2]string{{"varyg", ep9VARYG}, {"kotopi", ep9Kotopi}, {"hidive", ep9HIDIVE}},
			uncached:   []string{"kotopi"},
			tracks:     tracks,
			wait:       true,
			want:       "kotopi",
			fallback:   "varyg",
			logHas:     "waiting for it, falls back to",
			probeCalls: []string{"varyg", "hidive"},
		},
		{
			name:     "start instantly, English only on a lower cached release: it wins over a choice without English",
			entries:  [][2]string{{"aaa", "[A] Show - 09 (1080p)"}, {"kotopi", "[kotopi] Show - 09 (WEB 1080p) (sub. español)"}, {"bbb", "[B] Show - 09 (1080p)"}},
			uncached: []string{"kotopi"},
			tracks:   map[string]*trackprobe.Tracks{"aaa": subs(frASS), "bbb": subs(enASS)},
			want:     "bbb",
			logHas:   `started \"[B] Show - 09 (1080p)\" with English subtitles instead (profile order: spa > eng)`,
		},
		{
			name:       "a cached release with Spanish wins as before (both settings)",
			entries:    [][2]string{{"varyg", ep9VARYG}, {"kotopi", ep9Kotopi}, {"esp", "[Other] Show - 09 (1080p)"}},
			uncached:   []string{"kotopi"},
			tracks:     map[string]*trackprobe.Tracks{"varyg": tracks["varyg"], "esp": subs(enASS, esASS)},
			wait:       true,
			want:       "esp",
			logHas:     "Picked [Other] Show - 09 (1080p) (has spa subs) over " + ep9VARYG,
			logHasNot:  "isn't ready",
			probeCalls: []string{"varyg", "esp"},
		},
		{
			name:       "a cached kotopi is confirmed by its tracks and wins over VARYG",
			entries:    [][2]string{{"varyg", ep9VARYG}, {"kotopi", ep9Kotopi}},
			tracks:     tracks,
			want:       "kotopi",
			logHas:     "Picked " + ep9Kotopi + " (has spa subs) over " + ep9VARYG,
			probeCalls: []string{"varyg", "kotopi"},
		},
		{
			name:       "nothing preferred anywhere: the name-based choice, no language reason",
			entries:    [][2]string{{"aaa", "[A] Show - 09 (1080p)"}, {"bbb", "[B] Show - 09 (1080p)"}},
			tracks:     map[string]*trackprobe.Tracks{"aaa": subs(frASS), "bbb": subs(frASS)},
			want:       "aaa",
			logHas:     "No checked candidate has spa subs (2 checked), keeping [A] Show - 09 (1080p) (fre only)",
			logHasNot:  "isn't ready",
			probeCalls: []string{"aaa", "bbb"},
		},
		{
			name:       "a lower resolution never wins: an uncached 720p Spanish release is ignored, even with wait",
			entries:    [][2]string{{"varyg", ep9VARYG}, {"k720", "[kotopi] Show - 09 (WEB 720p) (sub. español)"}},
			uncached:   []string{"k720"},
			tracks:     tracks,
			wait:       true,
			want:       "varyg",
			logHasNot:  "isn't ready",
			probeCalls: []string{"varyg"},
		},
		{
			name:       "a lower resolution never wins: a cached 720p Spanish release isn't probed",
			entries:    [][2]string{{"varyg", ep9VARYG}, {"k720", "[kotopi] Show - 09 (WEB 720p) (sub. español)"}},
			tracks:     map[string]*trackprobe.Tracks{"varyg": tracks["varyg"], "k720": subs(esASS)},
			want:       "varyg",
			probeCalls: []string{"varyg"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pf := newProbeFixture(tc.entries...)
			for _, h := range tc.uncached {
				pf.cached[h] = false
			}
			linker := &slowLinker{}
			o := pf.options(linker, issue44Pref)
			o.ProviderID = "torbox"
			o.WaitForLanguage = tc.wait
			o.Probe = hangingProbe(tc.tracks)
			s, logs := newLoggedAutoSelect()

			res := pf.run(s, o)
			require.NotNil(t, res)
			out := logs.String()
			assert.Equal(t, tc.want, res.OriginalTorrent.InfoHash)
			if tc.fallback == "" {
				assert.Nil(t, res.Fallback)
			} else {
				require.NotNil(t, res.Fallback)
				assert.Equal(t, tc.fallback, res.Fallback.OriginalTorrent.InfoHash)
			}
			if tc.logHas != "" {
				assert.Contains(t, out, tc.logHas)
			}
			if tc.logHasNot != "" {
				assert.NotContains(t, out, tc.logHasNot)
			}
			if tc.probeCalls != nil {
				assert.Equal(t, tc.probeCalls, linker.Calls())
			}
			for _, h := range tc.uncached {
				assert.NotContains(t, linker.Calls(), h, "an uncached release is never probed")
			}
		})
	}
}

// A probe always overrides a name hint; a failed probe leaves the hint.
func TestPreferTracks_ProbeOverridesHint(t *testing.T) {
	t.Run("the name says Spanish, the tracks don't: the hint is ignored", func(t *testing.T) {
		pf := newProbeFixture(
			[2]string{"aaa", "[A] Show - 09 (1080p)"},
			[2]string{"liar", "[Liar] Show - 09 (1080p) (sub. español)"},
			[2]string{"ccc", "[C] Show - 09 (1080p)"},
		)
		o := pf.options(&slowLinker{}, issue44Pref)
		o.Probe = hangingProbe(map[string]*trackprobe.Tracks{
			"aaa":  subs(frASS),
			"liar": subs(enASS, esPGS), // Spanish only as images: doesn't count
			"ccc":  subs(enASS, esASS),
		})
		s, logs := newLoggedAutoSelect()
		res := pf.run(s, o)
		assert.Equal(t, "ccc", res.OriginalTorrent.InfoHash)
		assert.Contains(t, logs.String(), "[Liar] Show - 09 (1080p) (sub. español): eng subs")
	})
	t.Run("the probe of a hinted release fails: its name still counts", func(t *testing.T) {
		pf := newProbeFixture(
			[2]string{"aaa", "[A] Show - 09 (1080p)"},
			[2]string{"kotopi", "[kotopi] Show - 09 (WEB 1080p) (sub. español)"},
		)
		o := pf.options(&slowLinker{}, issue44Pref)
		o.Probe = func(ctx context.Context, link string) (*trackprobe.Tracks, error) {
			if strings.HasSuffix(link, "kotopi") {
				return nil, errors.New("connection reset")
			}
			return subs(enASS), nil
		}
		s, logs := newLoggedAutoSelect()
		res := pf.run(s, o)
		assert.Equal(t, "kotopi", res.OriginalTorrent.InfoHash)
		assert.Contains(t, logs.String(), "Picked [kotopi] Show - 09 (WEB 1080p) (sub. español) (spa subs by name) over [A] Show - 09 (1080p) (eng only)")
	})
	t.Run("a confirmed Spanish release beats one only promised by its name", func(t *testing.T) {
		pf := newProbeFixture(
			[2]string{"aaa", "[A] Show - 09 (1080p)"},
			[2]string{"hint", "[H] Show - 09 (1080p) (sub. español)"},
			[2]string{"real", "[R] Show - 09 (1080p)"},
		)
		pf.cached["hint"] = false
		o := pf.options(&slowLinker{}, issue44Pref)
		o.WaitForLanguage = true
		o.Probe = hangingProbe(map[string]*trackprobe.Tracks{"aaa": subs(enASS), "real": subs(esASS)})
		s, _ := newLoggedAutoSelect()
		res := pf.run(s, o)
		assert.Equal(t, "real", res.OriginalTorrent.InfoHash, "cached and confirmed: no reason to wait")
		assert.Nil(t, res.Fallback)
	})
	t.Run("hinted cached candidates are probed first", func(t *testing.T) {
		pf := newProbeFixture(
			[2]string{"aaa", "[A] Show - 09 (1080p)"},
			[2]string{"bbb", "[B] Show - 09 (1080p)"},
			[2]string{"ccc", "[C] Show - 09 (1080p)"},
			[2]string{"kotopi", "[kotopi] Show - 09 (WEB 1080p) (sub. español)"},
		)
		linker := &slowLinker{}
		o := pf.options(linker, issue44Pref)
		o.Probe = hangingProbe(map[string]*trackprobe.Tracks{"aaa": subs(enASS), "kotopi": subs(esASS)})
		s, _ := newLoggedAutoSelect()
		res := pf.run(s, o)
		assert.Equal(t, "kotopi", res.OriginalTorrent.InfoHash)
		assert.Equal(t, []string{"aaa", "kotopi"}, linker.Calls(), "found right after the choice, nothing else probed")
	})
}

// One slow file host costs only its own limit; the others are still probed.
func TestPreferTracks_PerCandidateTimeout(t *testing.T) {
	pf := newProbeFixture(
		[2]string{"aaa", "[A] Show - 09 (1080p)"},
		[2]string{"slow", "[Slow] Show - 09 (1080p)"},
		[2]string{"ccc", "[C] Show - 09 (1080p)"},
	)
	linker := &slowLinker{}
	o := pf.options(linker, issue44Pref)
	o.Budget = 2 * time.Second
	o.PerCandidate = 100 * time.Millisecond
	o.Probe = hangingProbe(map[string]*trackprobe.Tracks{"aaa": subs(enASS), "ccc": subs(esASS)}, "slow")
	s, logs := newLoggedAutoSelect()

	start := time.Now()
	res := pf.run(s, o)
	elapsed := time.Since(start)
	assert.Equal(t, "ccc", res.OriginalTorrent.InfoHash)
	assert.Equal(t, []string{"aaa", "slow", "ccc"}, linker.Calls())
	assert.Less(t, elapsed, 800*time.Millisecond)
	assert.NotContains(t, logs.String(), "budget spent")
	assert.Contains(t, logs.String(), "[Slow] Show - 09 (1080p): timed out")
}

func TestPreferTracks_Extension(t *testing.T) {
	entries := [][2]string{
		{"c1", "[C1] Show - 09 (1080p)"}, {"c2", "[C2] Show - 09 (1080p)"}, {"c3", "[C3] Show - 09 (1080p)"},
		{"c4", "[C4] Show - 09 (1080p)"}, {"c5", "[C5] Show - 09 (1080p)"}, {"c6", "[C6] Show - 09 (1080p)"},
		{"c7", "[C7] Show - 09 (1080p)"},
	}
	eng := map[string]*trackprobe.Tracks{}
	for _, e := range entries {
		eng[e[0]] = subs(enASS)
	}

	t.Run("nothing preferred after 4: up to 6 are checked", func(t *testing.T) {
		pf := newProbeFixture(entries...)
		linker := &slowLinker{}
		o := pf.options(linker, issue44Pref)
		o.Probe = hangingProbe(eng)
		s, logs := newLoggedAutoSelect()
		res := pf.run(s, o)
		assert.Equal(t, "c1", res.OriginalTorrent.InfoHash)
		assert.Equal(t, []string{"c1", "c2", "c3", "c4", "c5", "c6"}, linker.Calls())
		assert.Contains(t, logs.String(), "No candidate has spa subs in 4 checked, checking up to 2 more")
		assert.Contains(t, logs.String(), "No checked candidate has spa subs (6 checked)")
	})
	t.Run("Spanish found within the first 4: no extension", func(t *testing.T) {
		tracks := map[string]*trackprobe.Tracks{}
		for k, v := range eng {
			tracks[k] = v
		}
		tracks["c2"] = subs(esASS)
		pf := newProbeFixture(entries...)
		linker := &slowLinker{}
		o := pf.options(linker, issue44Pref)
		o.Probe = hangingProbe(tracks)
		s, logs := newLoggedAutoSelect()
		res := pf.run(s, o)
		assert.Equal(t, "c2", res.OriginalTorrent.InfoHash)
		assert.Equal(t, []string{"c1", "c2"}, linker.Calls())
		assert.NotContains(t, logs.String(), "checking up to")
	})
	t.Run("Spanish on the 5th: found by the extension", func(t *testing.T) {
		tracks := map[string]*trackprobe.Tracks{}
		for k, v := range eng {
			tracks[k] = v
		}
		tracks["c5"] = subs(esASS)
		pf := newProbeFixture(entries...)
		linker := &slowLinker{}
		o := pf.options(linker, issue44Pref)
		o.Probe = hangingProbe(tracks)
		s, _ := newLoggedAutoSelect()
		res := pf.run(s, o)
		assert.Equal(t, "c5", res.OriginalTorrent.InfoHash)
		assert.Equal(t, []string{"c1", "c2", "c3", "c4", "c5"}, linker.Calls())
	})
	t.Run("no extension once the base budget is spent", func(t *testing.T) {
		pf := newProbeFixture(entries...)
		linker := &slowLinker{}
		o := pf.options(linker, issue44Pref)
		o.Budget = 250 * time.Millisecond
		o.PerCandidate = 100 * time.Millisecond
		o.Probe = hangingProbe(eng, "c1", "c2", "c3")
		s, logs := newLoggedAutoSelect()
		start := time.Now()
		pf.run(s, o)
		assert.Less(t, time.Since(start), 600*time.Millisecond)
		assert.NotContains(t, linker.Calls(), "c5")
		assert.NotContains(t, logs.String(), "checking up to")
		assert.Contains(t, logs.String(), "budget spent")
	})
}

// Regression (fresh fansub not in TorBox yet): when TorBox can't read the waited-for release's
// file list without adding it (its swarm lookup times out), "wait for my language" still waits
// for it: the result says the file list is pending, and the stream start adds the release and
// chooses the file from the account. Before, the release was dropped and the English one
// started.
func TestPreferTracks_WaitedReleaseWithoutFileListStaysPending(t *testing.T) {
	pf := ep9Fixture(false)
	linker := &slowLinker{}
	o := pf.options(linker, issue44Pref)
	o.ProviderID = "torbox"
	o.PerCandidate = 150 * time.Millisecond
	o.Budget = 2 * time.Second
	o.WaitForLanguage = true
	o.Probe = hangingProbe(ep9Tracks())
	cachedResolve := o.resolve
	o.resolve = func(ctx context.Context, t *hibiketorrent.AnimeTorrent) (*Result, error) {
		if t.InfoHash == "kotopi" {
			t.MagnetLink = "magnet:?xt=urn:btih:kotopi"
			return nil, errors.Join(errors.New("torbox: torrent info timed out after 10s"), debrid.ErrFileListUnavailable)
		}
		return cachedResolve(ctx, t)
	}
	s, logs := newLoggedAutoSelect()

	res := pf.run(s, o)
	require.NotNil(t, res)
	assert.Equal(t, "kotopi", res.OriginalTorrent.InfoHash, "the Spanish release is still waited for")
	assert.True(t, res.FileListPending)
	assert.Empty(t, res.DebridFileID)
	require.NotNil(t, res.DebridTorrent)
	assert.Equal(t, "kotopi", res.DebridTorrent.Hash)
	assert.Equal(t, "magnet:?xt=urn:btih:kotopi", res.OriginalTorrent.MagnetLink)
	require.NotNil(t, res.Fallback)
	assert.Equal(t, "varyg", res.Fallback.OriginalTorrent.InfoHash)
	assert.False(t, res.Fallback.FileListPending)
	assert.Equal(t, "Spanish", res.WaitLanguage)
	assert.NotContains(t, logs.String(), "Could not find the episode file")
}

// Any other failure to resolve the waited-for release still starts the instant one.
func TestPreferTracks_WaitedReleaseOtherErrorStartsInstant(t *testing.T) {
	pf := ep9Fixture(false)
	o := pf.options(&slowLinker{}, issue44Pref)
	o.ProviderID = "torbox"
	o.PerCandidate = 150 * time.Millisecond
	o.Budget = 2 * time.Second
	o.WaitForLanguage = true
	o.Probe = hangingProbe(ep9Tracks())
	cachedResolve := o.resolve
	o.resolve = func(ctx context.Context, t *hibiketorrent.AnimeTorrent) (*Result, error) {
		if t.InfoHash == "kotopi" {
			return nil, errors.New("episode not found")
		}
		return cachedResolve(ctx, t)
	}
	s, _ := newLoggedAutoSelect()

	res := pf.run(s, o)
	require.NotNil(t, res)
	assert.Equal(t, "varyg", res.OriginalTorrent.InfoHash)
	assert.False(t, res.FileListPending)
	assert.Nil(t, res.Fallback)
}
