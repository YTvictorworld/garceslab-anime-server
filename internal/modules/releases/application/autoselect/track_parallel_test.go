package autoselect

import (
	"context"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/modules/releases/application/trackprobe"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// delayLinker is a debrid service whose links take a while, as TorBox's do
// for a torrent that isn't in the account yet (add it, wait until it's ready,
// ask for a link). It honours ctx like the real client and counts how many
// links are requested at once.
type delayLinker struct {
	delay map[string]time.Duration // info hash -> time to hand out the link
	hang  map[string]bool          // info hash -> never answers

	mu          sync.Mutex
	calls       []string
	keep        map[string]bool
	inFlight    int
	maxInFlight int
}

func (l *delayLinker) CachedFileLink(ctx context.Context, opts debrid.CachedFileLinkOptions) (*debrid.CachedFileLink, error) {
	hash := opts.InfoHash
	l.mu.Lock()
	l.calls = append(l.calls, hash)
	l.inFlight++
	l.maxInFlight = max(l.maxInFlight, l.inFlight)
	d, hang := l.delay[hash], l.hang[hash]
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.inFlight--
		l.mu.Unlock()
	}()

	var wait <-chan time.Time
	if !hang {
		timer := time.NewTimer(d)
		defer timer.Stop()
		wait = timer.C
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-wait:
	}
	return &debrid.CachedFileLink{URL: "stub://" + hash, Release: func(keep bool) {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.keep == nil {
			l.keep = map[string]bool{}
		}
		l.keep[hash] = keep
	}}, nil
}

func (l *delayLinker) Calls() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.calls...)
}

func (l *delayLinker) Kept() map[string]bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]bool{}
	for k, v := range l.keep {
		out[k] = v
	}
	return out
}

// The production case of #70 (Nia Liston ep 9, 2026-12-02): three cached
// candidates whose links each take longer than a third of the budget. Checked
// one after another, the budget ran out and nothing was learnt; side by side
// all three are read, well within the budget.
const (
	nia9DKB     = "[DKB] Kyouran Reijou Nia Liston - S01E09 [1080p][HEVC x265 10bit][BB53B922].mkv"
	nia9Doomdos = "[Doomdos] - Nia Liston The Merciless Maiden - S01E09 [1080p BILIBILI INTERNATIONAL WEB-DL].mkv"
	nia9MeGusta = "Nia.Liston.The.Merciless.Maiden.S01E09.1080p.HEVC.x265-MeGusta[EZTVx.to].mkv"
)

func nia9Fixture() *probeFixture {
	return newProbeFixture(
		[2]string{"dkb", nia9DKB},
		[2]string{"doomdos", nia9Doomdos},
		[2]string{"megusta", nia9MeGusta},
	)
}

func TestPreferTracks_SlowLinksAreCheckedSideBySide(t *testing.T) {
	pf := nia9Fixture()
	linker := &delayLinker{delay: map[string]time.Duration{
		"dkb": 450 * time.Millisecond, "doomdos": 450 * time.Millisecond, "megusta": 450 * time.Millisecond,
	}}
	o := pf.options(linker, issue44Pref)
	o.ProviderID = "torbox"
	// Scaled down from production (10 s budget, ~3.5-4.5 s per TorBox link):
	// one after another, three links need more than the budget.
	o.Budget = time.Second
	o.PerCandidate = 800 * time.Millisecond
	o.Stagger = 100 * time.Millisecond
	o.Probe = hangingProbe(map[string]*trackprobe.Tracks{
		"dkb":     subs(enASS),
		"doomdos": subs(enASS, esASS),
		"megusta": subs(enASS),
	})
	s, logs := newLoggedAutoSelect()

	start := time.Now()
	res := pf.run(s, o)
	elapsed := time.Since(start)
	out := logs.String()

	require.NotNil(t, res)
	assert.Equal(t, "doomdos", res.OriginalTorrent.InfoHash, "the release with Spanish is found")
	assert.Equal(t, []string{"dkb", "doomdos", "megusta"}, linker.Calls())
	assert.Less(t, elapsed, 900*time.Millisecond, "the links overlap instead of adding up")
	assert.NotContains(t, out, "timed out")
	assert.NotContains(t, out, "budget spent")
	assert.Contains(t, out, "Picked "+nia9Doomdos+" (has spa subs)")
	assert.Equal(t, 3, linker.maxInFlight, "the three links run at once")
	assert.True(t, linker.Kept()["doomdos"], "the pick's link is kept")
	assert.False(t, linker.Kept()["dkb"])
}

// Fast candidates (cache hits, quick hosts) still run one after another, so
// nothing is asked of the debrid service once the first preferred language
// is found.
func TestPreferTracks_FastCandidatesStayOneAtATime(t *testing.T) {
	pf := nia9Fixture()
	linker := &delayLinker{delay: map[string]time.Duration{"dkb": 5 * time.Millisecond, "doomdos": 5 * time.Millisecond, "megusta": 5 * time.Millisecond}}
	o := pf.options(linker, issue44Pref)
	o.Stagger = 200 * time.Millisecond
	o.Probe = hangingProbe(map[string]*trackprobe.Tracks{"dkb": subs(enASS), "doomdos": subs(esASS), "megusta": subs(esASS)})
	s, _ := newLoggedAutoSelect()
	res := pf.run(s, o)
	assert.Equal(t, "doomdos", res.OriginalTorrent.InfoHash)
	assert.Equal(t, []string{"dkb", "doomdos"}, linker.Calls(), "megusta is never asked for")
	assert.Equal(t, 1, linker.maxInFlight)
}

// At most Parallel candidates run at once; the next one starts when one ends.
func TestPreferTracks_ParallelLimit(t *testing.T) {
	entries := [][2]string{
		{"c1", "[C1] Show - 09 (1080p)"}, {"c2", "[C2] Show - 09 (1080p)"},
		{"c3", "[C3] Show - 09 (1080p)"}, {"c4", "[C4] Show - 09 (1080p)"},
	}
	pf := newProbeFixture(entries...)
	linker := &delayLinker{delay: map[string]time.Duration{"c1": 300 * time.Millisecond, "c2": 300 * time.Millisecond, "c3": 300 * time.Millisecond, "c4": 300 * time.Millisecond}}
	o := pf.options(linker, issue44Pref)
	o.Budget = 2 * time.Second
	o.PerCandidate = time.Second
	o.Stagger = 20 * time.Millisecond
	o.Parallel = 2
	o.ExtraCandidates = -1
	o.Probe = hangingProbe(map[string]*trackprobe.Tracks{"c4": subs(esASS)})
	s, _ := newLoggedAutoSelect()
	res := pf.run(s, o)
	assert.Equal(t, "c4", res.OriginalTorrent.InfoHash)
	assert.Equal(t, 2, linker.maxInFlight)
	assert.Equal(t, []string{"c1", "c2", "c3", "c4"}, linker.Calls())
}

// Once a candidate has the first preferred language and every candidate
// before it is done, the ones still running are stopped and their links
// released; the start doesn't wait for them.
func TestPreferTracks_StopsTheOthersOnceFound(t *testing.T) {
	pf := nia9Fixture()
	linker := &delayLinker{delay: map[string]time.Duration{"dkb": 250 * time.Millisecond}, hang: map[string]bool{"doomdos": true}}
	o := pf.options(linker, issue44Pref)
	o.Budget = 2 * time.Second
	o.PerCandidate = 1500 * time.Millisecond
	o.Stagger = 50 * time.Millisecond
	o.Probe = hangingProbe(map[string]*trackprobe.Tracks{"dkb": subs(esASS)})
	s, logs := newLoggedAutoSelect()

	start := time.Now()
	res := pf.run(s, o)
	elapsed := time.Since(start)
	assert.Equal(t, "dkb", res.OriginalTorrent.InfoHash)
	assert.Less(t, elapsed, 700*time.Millisecond, "doesn't wait for the hanging candidate")
	assert.Contains(t, logs.String(), nia9Doomdos+": not needed (stopped)")
	assert.Contains(t, logs.String(), "Kept "+nia9DKB+" (has spa subs)")
	assert.NotContains(t, logs.String(), "budget spent")
}

// When no candidate can be read in time, a CR/DSNP/NF WEB release counts by
// its source, and the log says why each one is unknown.
func TestPreferTracks_UnreadCandidatesUseTheirSource(t *testing.T) {
	const cr = "Show.S01E09.1080p.CR.WEB-DL.AAC2.0.H.264-VARYG.mkv"
	pf := newProbeFixture(
		[2]string{"dkb", "[DKB] Show - S01E09 [1080p][HEVC x265 10bit].mkv"},
		[2]string{"cr", cr},
	)
	linker := &delayLinker{hang: map[string]bool{"dkb": true, "cr": true}}
	o := pf.options(linker, issue44Pref)
	o.ProviderID = "torbox"
	o.Budget = time.Second
	o.PerCandidate = 150 * time.Millisecond
	o.Stagger = 50 * time.Millisecond
	s, logs := newLoggedAutoSelect()

	res := pf.run(s, o)
	out := logs.String()
	assert.Equal(t, "cr", res.OriginalTorrent.InfoHash)
	assert.Contains(t, out, "Picked "+cr+" (spa subs likely (CR release))")
	assert.Contains(t, out, "[DKB] Show - S01E09 [1080p][HEVC x265 10bit].mkv: timed out after 0.")
	assert.Contains(t, out, "s getting a link from the debrid service")
	assert.Contains(t, out, cr+": timed out after 0.")
	assert.Contains(t, out, "getting a link from the debrid service, spa subs likely (CR release)")
	assert.Contains(t, out, `"timedOut":2`)
	assert.Contains(t, out, `"step":"getting a link from the debrid service"`)
	assert.NotContains(t, out, "stub://")
}

// A guess never beats real tracks or a language in the name, and isn't used
// for candidates whose tracks were read.
func TestPreferTracks_SourceGuessIsTheWeakestSignal(t *testing.T) {
	const cr = "Show.S01E09.1080p.CR.WEB-DL.AAC2.0.H.264-VARYG.mkv"
	t.Run("read Spanish beats a guessed one", func(t *testing.T) {
		pf := newProbeFixture([2]string{"cr", cr}, [2]string{"es", "[B] Show - 09 (1080p)"})
		linker := &delayLinker{hang: map[string]bool{"cr": true}}
		o := pf.options(linker, issue44Pref)
		o.PerCandidate = 100 * time.Millisecond
		o.Stagger = 20 * time.Millisecond
		o.Probe = hangingProbe(map[string]*trackprobe.Tracks{"es": subs(esASS)})
		s, _ := newLoggedAutoSelect()
		assert.Equal(t, "es", pf.run(s, o).OriginalTorrent.InfoHash)
	})
	t.Run("a CR release read without Spanish counts by its tracks", func(t *testing.T) {
		pf := newProbeFixture([2]string{"a", "[A] Show - 09 (1080p)"}, [2]string{"cr", cr})
		linker := &delayLinker{hang: map[string]bool{"a": true}}
		o := pf.options(linker, issue44Pref)
		o.PerCandidate = 100 * time.Millisecond
		o.Stagger = 20 * time.Millisecond
		o.Probe = hangingProbe(map[string]*trackprobe.Tracks{"cr": subs(enASS)})
		s, logs := newLoggedAutoSelect()
		res := pf.run(s, o)
		assert.Equal(t, "cr", res.OriginalTorrent.InfoHash, "English seen in the tracks beats an unknown")
		assert.Contains(t, logs.String(), "(has eng subs)")
		assert.NotContains(t, logs.String(), "likely")
	})
	t.Run("not checked: no guess", func(t *testing.T) {
		pf := newProbeFixture([2]string{"a", "[A] Show - 09 (1080p)"}, [2]string{"cr", cr})
		linker := &delayLinker{}
		o := pf.options(linker, issue44Pref)
		o.TopN = 1
		o.ExtraCandidates = -1
		o.Probe = hangingProbe(map[string]*trackprobe.Tracks{"a": subs(enASS)})
		s, _ := newLoggedAutoSelect()
		assert.Equal(t, "a", pf.run(s, o).OriginalTorrent.InfoHash)
		assert.Equal(t, []string{"a"}, linker.Calls())
	})
	t.Run("a multi-subtitle name only breaks ties among unknowns", func(t *testing.T) {
		const multi = "[X] Show - 09 [1080p] [Multi-Subs].mkv"
		pf := newProbeFixture([2]string{"a", "[A] Show - 09 (1080p)"}, [2]string{"multi", multi})
		linker := &delayLinker{hang: map[string]bool{"a": true, "multi": true}}
		o := pf.options(linker, issue44Pref)
		o.PerCandidate = 100 * time.Millisecond
		o.Stagger = 20 * time.Millisecond
		s, logs := newLoggedAutoSelect()
		assert.Equal(t, "multi", pf.run(s, o).OriginalTorrent.InfoHash)
		assert.Contains(t, logs.String(), multi+": timed out after")
		assert.Contains(t, logs.String(), "multi-subtitle name")
	})
}

// The budget still bounds the whole step: candidates still running when it
// ends are reported as cut off by it, with the step they were in.
func TestPreferTracks_BudgetCutOffIsLogged(t *testing.T) {
	pf := nia9Fixture()
	linker := &delayLinker{hang: map[string]bool{"dkb": true, "doomdos": true, "megusta": true}}
	o := pf.options(linker, issue44Pref)
	o.ProviderID = "torbox"
	o.Budget = 300 * time.Millisecond
	o.PerCandidate = time.Second
	o.Stagger = 50 * time.Millisecond
	s, logs := newLoggedAutoSelect()

	start := time.Now()
	res := pf.run(s, o)
	assert.Less(t, time.Since(start), 600*time.Millisecond)
	assert.Equal(t, "dkb", res.OriginalTorrent.InfoHash)
	out := logs.String()
	assert.Equal(t, 4, strings.Count(out, "cut off by the time budget after 0."), "three in the summary, one in the decision line")
	assert.Contains(t, out, `"cutOff":3`)
	assert.Contains(t, out, "Stopped checking track languages (budget spent)")
	assert.Contains(t, out, "keeping "+nia9DKB+" (unknown: cut off by the time budget after 0.")
}

func TestSourceSubtitleGuess(t *testing.T) {
	rules := NewNameRules(nil)
	for name, want := range map[string]string{
		"Show.S01E09.1080p.CR.WEB-DL.AAC2.0.H.264-VARYG.mkv":                  "CR release",
		"[Erai-raws] Show - 10 [1080p CR WEB-DL AVC AAC][MultiSub][D2C0ADA4]": "CR release",
		"Bleach S03E17 1080p DSNP WEB-DL AAC2 0 H 264-playWEB.mkv":            "DSNP release",
		"Show.S01E01.1080p.NF.WEBRip.DDP2.0.x264-GROUP.mkv":                   "NF release",
		"Show.S01E09.1080p.AMZN.WEB-DL.JPN.AAC2.0.H.264.MSubs-ToonsHub.mkv":   "",
		nia9Doomdos: "",
		nia9DKB:     "",
		"Show.S01E09.1080p.BILI.WEB-DL.JPN.AAC2.0.H.265.MSubs-ToonsHub.mkv": "",
		"Show.S01E14.1080p.BluRay.CR.mkv":                                   "", // not a WEB release
	} {
		_, got := rules.SourceSubtitleGuess(name)
		assert.Equal(t, want, got, name)
	}
	assert.Equal(t, "spa subs likely (CR release)", issue44Pref.sourceGuess(rules, "Show.S01E09.1080p.CR.WEB-DL.mkv").label(nil))
	assert.Equal(t, 0, NewTrackPreference("ita", "", "").sourceGuess(rules, "Show.S01E09.1080p.CR.WEB-DL.mkv").value, "Italian isn't promised")
}

func TestMultiSubtitleName(t *testing.T) {
	rules := NewNameRules(nil)
	for name, want := range map[string]bool{
		"[DragsterPS] Yu-Gi-Oh! S01E02 [480p] [Multi-Audio] [Multi-Subs] [137EDBFA].mkv": true,
		"[Erai-raws] Show - 01 [720p CR WEB-DL AVC AAC][MultiSub][CC2767AF].mkv":         true,
		"Show.S01E09.1080p.AMZN.WEB-DL.JPN.AAC2.0.H.264.MSubs-ToonsHub.mkv":              true,
		"[Group] Show - 01 [Multi-Audio].mkv":                                            false,
		"[SubsPlease] Show - 01 (1080p).mkv":                                             false,
	} {
		assert.Equal(t, want, rules.MultiSubtitleName(name), name)
	}
}
