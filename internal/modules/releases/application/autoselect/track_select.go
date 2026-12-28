package autoselect

// Garceslab Anime: subtitle-aware debrid auto-select.
//
// Release names rarely say which subtitle languages a file has (a Crunchyroll
// WEB release has 8-10 tracks and says "MultiSub" at most), so after the
// name-based choice, the MKV headers of a few cached candidates are read over
// HTTP Range (see internal/torrents/trackprobe) and a release that really has
// the profile's preferred subtitle (or dub) language is preferred.
//
// Selection rule:
//   - Candidates: the name-based choice, then the cached torrents ranked below
//     it with the same resolution, those whose name hints at a preferred
//     subtitle language first ("sub. español", language_hints.go), up to TopN;
//     while nothing has the first preferred language, up to ExtraCandidates
//     more within ExtraBudget. A lower resolution is never picked.
//   - Each candidate has its own time limit (PerCandidate), so one slow file
//     host can't spend the whole budget. Checking one TorBox candidate that
//     isn't in the account takes 3-5 s (add it, wait until it's ready, ask for
//     a link, read the header), so a candidate still running after Stagger
//     gets company: the next one starts next to it (at most Parallel at once).
//     Fast candidates (cache hits, quick hosts) still run one after another.
//   - A candidate probed in the tracks counts by its tracks; one whose header
//     couldn't be read (and uncached ones, which can't be probed) counts by
//     its name's hint; a cached one that was checked but couldn't be read in
//     time, without a hint, by its source (a CR, DSNP or NF WEB release has
//     Spanish and English subtitles; source_guess.go). A probe always
//     overrides the hint and the guess.
//   - An uncached release with a better language than every cached one is
//     only picked with WaitForLanguage (the profile's "wait for the release
//     with my language"); its Result then carries the best cached one as
//     Fallback. Otherwise the best cached one starts and the reason is logged.
//   - The candidates are ranked by the preference: A candidate with a preferred dub language
//     (audio languages listed before Japanese) beats one with only preferred
//     subtitles, which beats one with neither. Within dubs and within
//     subtitles, the language's position in the preference list counts: with
//     "spa, eng", Spanish subtitles beat English ones. The best wins, ties go
//     to the higher rank, so the name-based choice stays unless a candidate is
//     strictly better.
//   - A subtitle track counts only if it is a full track (not forced, no
//     ignored label such as "Signs & Songs") the TV can show in direct play:
//     text (ASS/SSA, SRT, WebVTT), not images (PGS, VobSub). Tracks from cache
//     entries older than v2 have no codec and count as before (any codec).
//   - Probing stops at the first candidate with the first preferred language
//     (the best possible result), on a 429 (from the debrid API or the file
//     host), or when the budget or TopN is spent; the best candidate found so
//     far is used (the name-based choice if none).
//   - An uncached name-based choice is only checked when its name hints at a
//     preferred language; otherwise nothing is probed.
//   - No preference = no probing.

import (
	"context"
	"errors"
	"fmt"
	"path"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/releases/application/trackprobe"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/modules/releases/domain"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/5rahim/habari"
)

const (
	DefaultProbeTopN   = releases.DefaultProbeTopN
	DefaultProbeBudget = 10 * time.Second
	// A TorBox candidate that isn't in the account needs 3-5 s (#70: adding
	// it took 0.6-5.1 s, its link 0.4-2.8 s in production), so 3.5 s cut off
	// about half of them. The budget still bounds the whole step.
	DefaultProbePerCandidate = 8 * time.Second
	DefaultProbePace         = 500 * time.Millisecond
	// A candidate still running after DefaultProbeStagger gets the next one
	// started next to it, up to DefaultProbeParallel at once.
	DefaultProbeStagger  = 1 * time.Second
	DefaultProbeParallel = 3
	// lateResolveTimeout bounds finding the file of a candidate that wasn't
	// reached but whose name promises a preferred language (after probing).
	lateResolveTimeout = 3500 * time.Millisecond
	// The extension while nothing has the first preferred language: up to 2
	// more candidates (6 in all), started within the base budget, and nothing
	// runs past base + 5 s (15 s).
	DefaultProbeExtraCandidates = 2
	DefaultProbeExtraBudget     = 5 * time.Second
	// Finding the file of an uncached release to wait for can need the debrid
	// service's swarm lookup (TorBox: up to 10 s).
	DefaultUncachedResolveTimeout = 12 * time.Second
)

type (
	// TrackPreference is the contract's TrackPreference with the selection rules' methods.
	TrackPreference releases.TrackPreference

	// TrackProbeOptions are the contract's TrackProbeOptions (FindBestTorrent's WithTrackProbe)
	// with the package's own preference type and the test and search hooks.
	TrackProbeOptions struct {
		releases.TrackProbeOptions
		// Preference shadows the contract's: the same value, with the rules' methods.
		Preference TrackPreference

		// resolve finds the episode file of a candidate (tests).
		resolve func(ctx context.Context, t *hibiketorrent.AnimeTorrent) (*Result, error)
		// identity is the search's "same work?" check (identity.go), set by FindBestTorrent.
		identity *identityCheck
	}

	findConfig struct {
		trackProbe *TrackProbeOptions
	}
)

// newTrackProbeOptions converts the contract's options.
func newTrackProbeOptions(o *releases.TrackProbeOptions) *TrackProbeOptions {
	return &TrackProbeOptions{TrackProbeOptions: *o, Preference: TrackPreference(o.Preference)}
}

// cacheGet reads the probe cache (none: nothing cached).
func (o *TrackProbeOptions) cacheGet(key string) (*trackprobe.Tracks, bool) {
	if o.Cache == nil {
		return nil, false
	}
	return o.Cache.Get(key)
}

// cachePut writes the probe cache (none: nothing to write).
func (o *TrackProbeOptions) cachePut(key string, tracks *trackprobe.Tracks) error {
	if o.Cache == nil {
		return nil
	}
	return o.Cache.Put(key, tracks)
}

// NewTrackPreference builds a preference from the TV player's comma-separated
// settings ("spa, es, spanish").
func NewTrackPreference(subtitles, audio, ignoredLabels string) TrackPreference {
	return NewTrackPreferenceWith(nil, subtitles, audio, ignoredLabels)
}

// NewTrackPreferenceWith is NewTrackPreference on a shared language table (nil: a new one).
func NewTrackPreferenceWith(langs *trackprobe.Languages, subtitles, audio, ignoredLabels string) TrackPreference {
	p := TrackPreference{Subtitles: langs.ParseList(subtitles)}
	for _, l := range langs.ParseList(audio) {
		if l == "ja" {
			break
		}
		p.Dub = append(p.Dub, l)
	}
	if strings.TrimSpace(ignoredLabels) == "" {
		ignoredLabels = "signs, songs" // the TV's default
	}
	for _, part := range strings.Split(ignoredLabels, ",") {
		if v := strings.ToLower(strings.TrimSpace(part)); v != "" {
			p.IgnoredLabels = append(p.IgnoredLabels, v)
		}
	}
	return p
}

// IsEmpty tells whether there is nothing to look for.
func (p TrackPreference) IsEmpty() bool {
	return len(p.Subtitles) == 0 && len(p.Dub) == 0
}

// trackScore is what a candidate offers of the preference. Values order the
// candidates: -1 unknown (not probed, not an MKV), 0 nothing preferred, then
// preferred subtitles, then a preferred dub; the earlier a language is in its
// preference list, the higher the value.
type trackScore struct {
	value  int
	lang   string // canonical key of the matched language
	dub    bool
	hinted bool   // from the release name, not from its tracks
	guess  string // from the release's source ("CR release"), not from its tracks
}

// label is the short text for logs: "spa subs", "spa dub", "spa subs by name".
func (s trackScore) label(langs *trackprobe.Languages) string {
	if s.value <= 0 {
		return "nothing preferred"
	}
	l := langs.Code3(s.lang) + " subs"
	if s.dub {
		l = langs.Code3(s.lang) + " dub"
	}
	switch {
	case s.hinted:
		l += " by name"
	case s.guess != "":
		l += " likely (" + s.guess + ")"
	}
	return l
}

// hasLabel is label for "Picked X (has spa subs)" / "Picked X (spa subs by name)".
func (s trackScore) hasLabel(langs *trackprobe.Languages) string {
	if s.hinted || s.guess != "" || s.value <= 0 {
		return s.label(langs)
	}
	return "has " + s.label(langs)
}

// subValue and dubValue map a preference position to a score value.
func (p TrackPreference) subValue(rank int) int { return len(p.Subtitles) - rank }
func (p TrackPreference) dubValue(rank int) int { return len(p.Subtitles) + len(p.Dub) - rank }

// top is the best possible score: the first preferred dub, else the first
// preferred subtitle language. Probing stops once a candidate has it.
func (p TrackPreference) top() trackScore {
	if len(p.Dub) > 0 {
		return trackScore{value: p.dubValue(0), lang: p.Dub[0], dub: true}
	}
	if len(p.Subtitles) > 0 {
		return trackScore{value: p.subValue(0), lang: p.Subtitles[0]}
	}
	return trackScore{}
}

func (p TrackPreference) score(tr *trackprobe.Tracks) trackScore {
	if tr == nil || tr.NotMatroska {
		return trackScore{value: -1}
	}
	if rank := firstRank(p.Dub, tr.Audio, func(trackprobe.Track) bool { return true }); rank >= 0 {
		return trackScore{value: p.dubValue(rank), lang: p.Dub[rank], dub: true}
	}
	if rank := firstRank(p.Subtitles, tr.Subtitles, func(t trackprobe.Track) bool { return p.usableSubtitle(t, tr.CodecsUnknown) }); rank >= 0 {
		return trackScore{value: p.subValue(rank), lang: p.Subtitles[rank]}
	}
	return trackScore{}
}

// firstRank returns the position in want of the most preferred language that
// one of the tracks accepted by ok has, or -1.
func firstRank(want []string, tracks []trackprobe.Track, ok func(trackprobe.Track) bool) int {
	best := -1
	for _, t := range tracks {
		if !ok(t) {
			continue
		}
		for _, l := range t.Languages {
			for i, w := range want {
				if l == w && (best < 0 || i < best) {
					best = i
				}
			}
		}
	}
	return best
}

// usableSubtitle tells whether a subtitle track counts for the preference: a
// full track (not forced, no ignored label) that the TV can show in direct
// play (text, not images). Tracks without codecs (cache v1) are not checked
// for their codec, as before codecs were recorded.
func (p TrackPreference) usableSubtitle(t trackprobe.Track, codecsUnknown bool) bool {
	return p.subtitleIssue(t, codecsUnknown) == ""
}

// subtitleIssue says why a subtitle track doesn't count ("forced", "signs",
// "pgs"), or "" when it does.
func (p TrackPreference) subtitleIssue(t trackprobe.Track, codecsUnknown bool) string {
	switch {
	case t.Forced:
		return "forced"
	case p.ignoredLabel(t.Name) != "":
		return p.ignoredLabel(t.Name)
	case !codecsUnknown && !trackprobe.DirectPlayText(t.CodecID):
		return trackprobe.CodecLabel(t.CodecID)
	}
	return ""
}

// ignoredLabel returns the ignored label found in a track name, or "".
func (p TrackPreference) ignoredLabel(name string) string {
	lower := strings.ToLower(name)
	if lower == "" {
		return ""
	}
	for _, l := range p.IgnoredLabels {
		if strings.Contains(lower, l) {
			return l
		}
	}
	return ""
}

// describeTracks is the short text for logs of what a file has: its subtitle
// languages, a language whose tracks all don't count marked with why
// ("eng, spa(pgs) only", "spa(forced) only", "no subs").
func (p TrackPreference) describeTracks(tr *trackprobe.Tracks, err error, langs *trackprobe.Languages) string {
	switch {
	case err != nil:
		return "unknown"
	case tr == nil || tr.NotMatroska:
		return "not mkv"
	}
	type langInfo struct {
		usable bool
		issue  string
	}
	var order []string
	info := map[string]*langInfo{}
	for _, t := range tr.Subtitles {
		issue := p.subtitleIssue(t, tr.CodecsUnknown)
		for _, l := range t.Languages {
			li, ok := info[l]
			if !ok {
				li = &langInfo{issue: issue}
				info[l] = li
				order = append(order, l)
			}
			if issue == "" {
				li.usable = true
			}
		}
	}
	if len(order) == 0 {
		return "no subs"
	}
	codes := make([]string, 0, len(order))
	for _, l := range order {
		c := langs.Code3(l)
		if li := info[l]; !li.usable {
			c += "(" + li.issue + ")"
		}
		codes = append(codes, c)
	}
	return strings.Join(codes, ", ") + " only"
}

type probedCandidate struct {
	torrent *hibiketorrent.AnimeTorrent
	rank    int  // position in the ranked list
	cached  bool // instantly available on the debrid service
	res     *Result
	tracks  *trackprobe.Tracks
	err     error
	probed  bool   // tracks were read (probe or cache)
	timeout bool   // the per-candidate limit ended its probe
	cutOff  bool   // the time budget ended its probe
	stopped bool   // cancelled: another candidate already has the first preferred language
	stage   string // what it was doing when it ended ("getting a link from the debrid service")
	elapsed time.Duration
	hint    trackScore // what its name promises
	guess   trackScore // what its source promises (only used when it was checked but not read)
	maybe   bool       // multi-subtitle name, checked but not read: a tie-break only
	score   trackScore // what counts: the tracks, else the name, else the source
	link    *debrid.CachedFileLink
	// Garceslab Anime: the "same work?" verdict (identity.go) and its tier (3 confirmed or still
	// checkable, 2 unknown, 1 suspicious, 0 another work: never picked).
	ident    identity
	identWhy string
	tier     int
	// Garceslab Anime (#100, plan §6): how the file plays on the requesting device and its
	// subtitle level there (releases/domain's ranking; set by settle).
	fit   releases.PlaybackFit
	level int
}

// rankKey is what the device-aware rules compare.
func (pc *probedCandidate) rankKey() domain.Rank {
	f := domain.Fit(pc.fit)
	return domain.Rank{Group: domain.GroupOf(f), Subtitles: pc.level, Fit: f}
}

// playsHere tells whether the candidate may end the search: it plays on the device without a
// video conversion (always, without device ranking).
func (pc *probedCandidate) playsHere(o *TrackProbeOptions) bool {
	return o.Fit == nil || domain.GroupOf(domain.Fit(pc.fit)) == domain.GroupPlaysHere
}

// judge sets the candidate's "same work?" verdict. A cached candidate whose length can still be
// read counts as confirmed until it is read (it is checked before it is picked). Unknown ones
// rank below confirmed ones only when the results show another work (or for a movie).
func (pc *probedCandidate) judge(c *identityCheck) {
	if !c.active() {
		pc.ident, pc.identWhy, pc.tier = identityUnknown, "", 2
		return
	}
	pc.ident, pc.identWhy = c.verdict(pc.torrent)
	pc.tier = tierOf(pc.ident, pc.checkable(c))
	if pc.tier == 2 && !c.ref.movie && !c.isContested() {
		// Nothing in the results points to another work: an unknown series release is as good
		// as a confirmed one (a header that timed out isn't held against it, #70). A movie
		// always prefers the releases with its year.
		pc.tier = 3
	}
}

// checkable tells whether the candidate's length can still be read before it is picked.
func (pc *probedCandidate) checkable(c *identityCheck) bool {
	return pc.cached && c.needsLength(pc.torrent.InfoHash) && c.timeLeft() > 0
}

// sameWork tells whether the candidate's language may end the search: it is confirmed as the
// requested work (or nothing can be checked).
func (pc *probedCandidate) sameWork(c *identityCheck) bool {
	return !pc.rejected() && (pc.ident == identityConfirmed || !c.lengthCheck())
}

// rejected tells whether the candidate is another work.
func (pc *probedCandidate) rejected() bool {
	return pc.ident == identityRejected
}

// unread tells whether the candidate's episode file was found but its tracks
// couldn't be read (timeout, cut off, error): then its source counts.
func (pc *probedCandidate) unread() bool {
	return pc.res != nil && !pc.probed && !pc.stopped && (pc.err != nil || pc.timeout || pc.cutOff)
}

// whyUnknown says why the tracks are unknown, for logs: "timed out after 8.0s
// getting a link from TorBox", "cut off by the time budget after 3.2s reading
// the header".
func (pc *probedCandidate) whyUnknown() string {
	secs := fmt.Sprintf("%.1fs", pc.elapsed.Seconds())
	switch {
	case pc.timeout:
		return "timed out after " + secs + " " + pc.stage
	case pc.cutOff:
		return "cut off by the time budget after " + secs + " " + pc.stage
	case pc.err != nil:
		return "failed after " + secs + " " + pc.stage
	}
	return ""
}

// confirmed tells whether the score comes from real tracks of an MKV file.
func (pc *probedCandidate) confirmed() bool {
	return pc.probed && pc.tracks != nil && !pc.tracks.NotMatroska
}

// settle sets the score that counts: the tracks when they were read (a probe
// always overrides the name: no usable Spanish track = no Spanish), else the
// name's hint, else unknown.
func (pc *probedCandidate) settle(o *TrackProbeOptions) {
	p := o.Preference
	switch {
	case pc.confirmed():
		pc.score = p.score(pc.tracks)
	case pc.hint.value > 0:
		pc.score = pc.hint
	case pc.unread() && pc.guess.value > 0:
		pc.score = pc.guess
	default:
		pc.score = trackScore{value: -1}
	}
	pc.place(o)
}

// place sets the candidate's device fit and subtitle level (plan §6): read tracks count by the
// device (what it draws, what translation and OCR can make Spanish); a name's hint or a source's
// guess counts as a preferred language; nothing known counts as no subtitles. The fit is only
// known for read tracks with their video recorded (cache v4).
func (pc *probedCandidate) place(o *TrackProbeOptions) {
	p := o.Preference
	pc.fit = releases.FitUnknown
	switch {
	case pc.confirmed():
		if o.Fit != nil && !pc.tracks.VideoUnknown {
			pc.fit = o.Fit(pc.tracks)
		}
		if pc.score.dub {
			pc.level = domain.SubtitlesPreferredDub
			return
		}
		subs := make([]domain.SubtitleTrack, 0, len(pc.tracks.Subtitles))
		for _, t := range pc.tracks.Subtitles {
			subs = append(subs, domain.SubtitleTrack{
				Languages: t.Languages,
				// Tracks of a cache entry without codecs count as text, as they did before.
				Text:  t.Kind == releases.KindText || pc.tracks.CodecsUnknown,
				Image: t.Kind == releases.KindImage,
				Full:  !t.Forced && p.ignoredLabel(t.Name) == "",
			})
		}
		pc.level = domain.SubtitleLevel(subs, p.Subtitles, o.Translatable, o.DrawsImageSubtitles)
	case pc.score.value > 0 && pc.score.dub:
		pc.level = domain.SubtitlesPreferredDub
	case pc.score.value > 0:
		pc.level = domain.SubtitlesPreferred
	default:
		pc.level = domain.SubtitlesNone
	}
}

// better orders candidates for the decision: the preferred language first,
// then a language seen in the tracks over one promised by the name, over one
// guessed from the source, then the rank. Unknown and "nothing preferred" are
// equal (an unread multi-subtitle release goes first among them), so the
// name-based choice stays unless a candidate is strictly better.
func better(a, b *probedCandidate) bool {
	// Garceslab Anime: the same work first (identity.go), then how it plays on the device and
	// its subtitles there (plan §6, releases/domain), then the language.
	if a.tier != b.tier {
		return a.tier > b.tier
	}
	if c := domain.CompareRank(a.rankKey(), b.rankKey()); c != 0 {
		return c < 0
	}
	av, bv := max(a.score.value, 0), max(b.score.value, 0)
	if av != bv {
		return av > bv
	}
	if av > 0 {
		if ca, cb := a.certainty(), b.certainty(); ca != cb {
			return ca > cb
		}
	} else if am, bm := a.maybe && a.unread(), b.maybe && b.unread(); am != bm {
		return am
	}
	if a.rank != b.rank {
		return a.rank < b.rank
	}
	// The last tie-break: playing directly before being repackaged.
	return domain.CompareDirect(a.rankKey(), b.rankKey()) < 0
}

// certainty ranks where a score comes from: the tracks, the name, the source.
func (pc *probedCandidate) certainty() int {
	switch {
	case pc.confirmed():
		return 3
	case pc.score.hinted:
		return 2
	case pc.score.guess != "":
		return 1
	}
	return 0
}

// describe is the short text for logs of what a candidate has.
func (pc *probedCandidate) describe(p TrackPreference, langs *trackprobe.Languages) string {
	if pc.confirmed() || (pc.probed && pc.hint.value <= 0) {
		return p.describeTracks(pc.tracks, pc.err, langs)
	}
	if pc.hint.value > 0 {
		return pc.hint.label(langs)
	}
	if pc.unread() {
		// The reason, and what the source promises: "unknown: timed out
		// after 8.0s getting a link from TorBox; spa subs likely (CR release)".
		d := "unknown: " + pc.whyUnknown()
		if pc.score.guess != "" {
			d += "; " + pc.score.label(langs)
		} else if pc.maybe {
			d += "; multi-subtitle name"
		}
		return d
	}
	return p.describeTracks(pc.tracks, pc.err, langs)
}

// preferTracks runs the subtitle-aware step on top of the name-based choice.
func (s *AutoSelect) preferTracks(
	ctx context.Context,
	media *anilist.CompleteAnime,
	episodeNumber int,
	ranked []*hibiketorrent.AnimeTorrent,
	chosen *Result,
	cached map[string]bool,
	o *TrackProbeOptions,
	debridClient debrid.Provider,
) *Result {
	if o == nil || chosen == nil || chosen.OriginalTorrent == nil || o.Preference.IsEmpty() || o.Linker == nil {
		return chosen
	}
	topN := o.TopN
	if topN <= 0 {
		return chosen
	}
	pref := o.Preference
	idc := o.identity
	winner := chosen.OriginalTorrent
	winnerHint := pref.hintScore(s.rules, winner.Name)
	if !cached[winner.InfoHash] && winnerHint.value <= 0 {
		s.logger.Debug().Msg("autoselect: Name-based choice is not cached, not checking subtitle languages")
		return chosen
	}

	winnerIdx := -1
	for i, t := range ranked {
		if t == winner {
			winnerIdx = i
			break
		}
	}
	if winnerIdx < 0 {
		return chosen
	}

	// Candidates: the choice, then the same-resolution torrents ranked below it.
	// Cached ones are probed (those whose name hints at a preferred language
	// first); uncached ones count only by their name.
	extraN := o.ExtraCandidates
	if extraN == 0 {
		extraN = DefaultProbeExtraCandidates
	}
	extraN = max(extraN, 0)
	maxProbe := topN + extraN

	res := strings.ToLower(habari.Parse(winner.Name).VideoResolution)
	first := &probedCandidate{torrent: winner, rank: winnerIdx, cached: cached[winner.InfoHash], res: chosen, hint: winnerHint,
		guess: pref.sourceGuess(s.rules, winner.Name), maybe: s.rules.MultiSubtitleName(winner.Name)}
	var hintedCached, otherCached, uncached []*probedCandidate
	if !first.cached {
		uncached = append(uncached, first)
	}
	for i, t := range ranked[winnerIdx+1:] {
		if t.InfoHash == "" || strings.ToLower(habari.Parse(t.Name).VideoResolution) != res {
			continue
		}
		pc := &probedCandidate{torrent: t, rank: winnerIdx + 1 + i, cached: cached[t.InfoHash], hint: pref.hintScore(s.rules, t.Name),
			guess: pref.sourceGuess(s.rules, t.Name), maybe: s.rules.MultiSubtitleName(t.Name)}
		switch {
		case !pc.cached:
			if pc.hint.value > 0 {
				uncached = append(uncached, pc)
			}
		case pc.hint.value > 0:
			hintedCached = append(hintedCached, pc)
		default:
			otherCached = append(otherCached, pc)
		}
	}
	slices.SortStableFunc(hintedCached, func(a, b *probedCandidate) int { return b.hint.value - a.hint.value })
	var list []*probedCandidate
	if first.cached {
		list = append(list, first)
	}
	list = append(list, hintedCached...)
	list = append(list, otherCached...)
	if len(list) > maxProbe {
		list = list[:maxProbe]
	}

	budget := durationOr(o.Budget, DefaultProbeBudget)
	extraBudget := durationOr(o.ExtraBudget, DefaultProbeExtraBudget)
	perCandidate := durationOr(o.PerCandidate, DefaultProbePerCandidate)
	pace := durationOr(o.Pace, DefaultProbePace)
	probe, resolve := s.probeFuncs(media, episodeNumber, o, debridClient)

	// The base budget bounds the first topN candidates; the extension (only
	// while nothing has the first preferred language) may start before the
	// base budget is spent and runs until base + extra at most.
	start := time.Now()
	bctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	ectx, cancelExtra := context.WithTimeout(ctx, budget+extraBudget)
	defer cancelExtra()

	what := "subtitle"
	if len(pref.Subtitles) == 0 {
		what = "audio"
	}
	top := pref.top()
	stopReason := ""
	extended := false
	stagger := durationOr(o.Stagger, DefaultProbeStagger)
	parallel := o.Parallel
	if parallel <= 0 {
		parallel = DefaultProbeParallel
	}
	gate := &paceGate{pace: pace}

	// Candidates run in list order. The next one starts when the running ones
	// are done, or next to them once the last one has run for stagger (at most
	// parallel at once): a slow TorBox candidate doesn't hold up the others,
	// and fast ones (cache hits) still run one after another.
	type probeDone struct {
		i    int
		stop string
	}
	results := make(chan probeDone, len(list))
	cancels := make([]context.CancelFunc, len(list))
	finished := make([]bool, len(list))
	stopping := make([]bool, len(list)) // cancelled because another one has the language
	started, running := 0, 0
	var lastStart time.Time
	found := false // a candidate has the first preferred language, all before it are done

	// hasTop tells whether a finished candidate has the first preferred
	// language in its tracks.
	hasTop := func() bool {
		for i := 0; i < started; i++ {
			if finished[i] && list[i].confirmed() && list[i].score.value >= top.value && list[i].sameWork(idc) && list[i].playsHere(o) {
				return true
			}
		}
		return false
	}
	// hasTopAnyGroup is hasTop without the device condition: a candidate with the first preferred
	// language that needs a conversion (or whose fit is unknown) doesn't end the search within the
	// base budget, but no extension is started for it (#100): "nothing plays here" cases (HEVC only
	// in Firefox, Hi10p only on the TV) don't always probe the extra candidates too.
	hasTopAnyGroup := func() bool {
		for i := 0; i < started; i++ {
			if finished[i] && list[i].confirmed() && list[i].score.value >= top.value && list[i].sameWork(idc) {
				return true
			}
		}
		return false
	}
	launch := func(i int, parent context.Context) {
		pc := list[i]
		total := min(len(list), topN)
		if extended {
			total = len(list)
		}
		detail := fmt.Sprintf("Checking %s languages… (%d/%d)", what, i+1, total)
		s.updateStep(ctx, "probing", detail)
		if o.OnProgress != nil {
			o.OnProgress(detail)
		}
		s.updateCandidateStatus(ctx, pc.torrent.Name, "analyzing")
		// One slow file host can't spend the whole budget: each candidate
		// (finding its file, the link and the header) has its own limit.
		cctx, cancelCandidate := context.WithTimeout(parent, perCandidate)
		cancels[i] = cancelCandidate
		started, running, lastStart = started+1, running+1, time.Now()
		go func() {
			results <- probeDone{i: i, stop: s.probeCandidate(ctx, cctx, parent, pc, o, probe, resolve, gate)}
		}()
	}

	for {
		// Start the next candidate when nothing runs, or next to the running
		// ones once the last one has run for stagger.
		canStart := stopReason == "" && !found && started < len(list) &&
			(running == 0 || (running < parallel && time.Since(lastStart) >= stagger))
		if canStart {
			i := started
			parent := bctx
			if i >= topN {
				// Only while nothing has the first preferred language, and
				// never after the base budget.
				switch {
				case hasTop(), hasTopAnyGroup():
					canStart = false
				case time.Since(start) >= budget:
					stopReason = "budget spent"
					canStart = false
				default:
					if !extended {
						extended = true
						s.logger.Info().Msgf("autoselect: No candidate has %s in %d checked, checking up to %d more", top.label(s.rules.langs), i, min(extraN, len(list)-i))
					}
					parent = ectx
				}
			}
			if canStart && parent.Err() != nil {
				stopReason = "budget spent"
				canStart = false
			}
			if canStart {
				launch(i, parent)
				continue
			}
		}
		if running == 0 {
			break
		}

		// Wait for a result, or for the moment the next one may start.
		var wake <-chan time.Time
		var timer *time.Timer
		if stopReason == "" && !found && started < len(list) && running < parallel {
			timer = time.NewTimer(max(stagger-time.Since(lastStart), 0))
			wake = timer.C
		}
		select {
		case <-wake:
			continue
		case r := <-results:
			if timer != nil {
				timer.Stop()
			}
			running--
			finished[r.i] = true
			cancels[r.i]()
			pc := list[r.i]
			t := pc.torrent
			pc.stopped = stopping[r.i] // the worker is done: pc is ours now
			if pc.cutOff && stopReason == "" {
				stopReason = "budget spent"
			}
			if r.stop == "rate limited" || isRateLimited(pc.err) {
				stopReason = "rate limited"
			}
			if pc.stopped {
				continue
			}
			pc.settle(o)
			pc.judge(idc)
			if r.i > 0 {
				s.updateCandidateStatus(ctx, t.Name, "waiting")
			}
			if pc.err != nil && !isRateLimited(pc.err) {
				s.logger.Debug().Str("name", t.Name).Str("error", pc.err.Error()).Str("step", pc.stage).
					Int64("ms", pc.elapsed.Milliseconds()).Msg("autoselect: Could not read the tracks of a candidate")
			}
			// Only the first preferred language, seen in the tracks, ends the
			// search: a candidate with a later one (English when Spanish comes
			// first) may be beaten, and a name may promise what the file lacks.
			// The candidates before it in the list must be done first (they
			// rank above it).
			for k := 0; k < started && !found; k++ {
				if !finished[k] {
					break
				}
				// Garceslab Anime (#100): and it plays on the device without a conversion.
				if list[k].confirmed() && list[k].score.value >= top.value && list[k].sameWork(idc) && list[k].playsHere(o) {
					found = true
				}
			}
			if found || stopReason == "rate limited" {
				// The running ones aren't needed (or would hit the limit).
				for k := 0; k < started; k++ {
					if !finished[k] {
						stopping[k] = found
						cancels[k]()
					}
				}
			}
		}
	}
	reached := started
	if stopReason == "rate limited" {
		idc.stopProbes() // no more header reads for the "same work?" check either
	}
	// Every candidate's score (settle is idempotent): the tracks when read,
	// else the name (also for those not reached, and for uncached ones).
	for _, pc := range list {
		pc.settle(o)
	}
	for _, pc := range uncached {
		pc.settle(o)
	}
	// Garceslab Anime: the "same work?" verdicts, now that every length read is known (a misfit
	// of a first episode only rejects when another release fits).
	for _, pc := range list {
		pc.judge(idc)
	}
	for _, pc := range uncached {
		pc.judge(idc)
	}

	// The best instantly available candidate (cached; resolved when it wasn't
	// reached), and the best one that isn't ready yet.
	var instant *probedCandidate
	pool := slices.Clone(list)
	slices.SortStableFunc(pool, func(a, b *probedCandidate) int {
		if better(a, b) {
			return -1
		}
		if better(b, a) {
			return 1
		}
		return 0
	})
	for i := 0; i < len(pool); i++ {
		pc := pool[i]
		if pc.rejected() {
			continue // another work: never picked, whatever its language (identity.go)
		}
		if pc.res == nil {
			if pc.score.value <= 0 && !first.rejected() {
				continue // not reached and nothing promised: never better than the choice
			}
			rctx, rcancel := context.WithTimeout(ctx, min(perCandidate, lateResolveTimeout))
			r, err := resolveWithin(rctx, resolve, pc.torrent)
			rcancel()
			if err != nil || r == nil || r.DebridTorrent == nil {
				continue
			}
			pc.res = r
		}
		if pc.checkable(idc) {
			// Garceslab Anime: a candidate whose length wasn't read is checked before it is
			// picked, within the budget; then every verdict and the order are redone.
			s.checkLength(ctx, pc, o, probe, resolve, gate, perCandidate)
			for _, other := range pool {
				other.settle(o)
				other.judge(idc)
			}
			slices.SortStableFunc(pool, func(a, b *probedCandidate) int {
				if better(a, b) {
					return -1
				}
				if better(b, a) {
					return 1
				}
				return 0
			})
			i = -1
			continue
		}
		instant = pc
		break
	}
	var waiting *probedCandidate
	for _, pc := range uncached {
		// An uncached release can't be checked before it is downloaded: it is only waited for
		// when nothing in the results points to another work with the same name, or when its
		// source or name confirms it (identity.go).
		if pc.rejected() || pc.ident == identitySuspicious || (idc.isContested() && pc.ident != identityConfirmed) {
			continue
		}
		if waiting == nil || better(pc, waiting) {
			waiting = pc
		}
	}

	// The checked candidates' summary, one line.
	s.logProbeSummary(list[:reached], uncached, time.Since(start), stopReason)

	result, picked := chosen, first
	if instant != nil {
		result, picked = instant.res, instant
	} else if first.rejected() {
		// The name-based choice is another work and no checked candidate is left: the final
		// check (verifyPick) looks further down the list.
		s.logger.Info().Msgf("autoselect: %s is another work (%s), looking for another release", winner.Name, first.identWhy)
		s.releaseLinks(list, nil)
		s.updateCandidateStatus(ctx, winner.Name, "skipped")
		return chosen
	}
	baseline := 0
	if instant != nil {
		baseline = max(instant.score.value, 0)
	}
	if waiting != nil && waiting.score.value > baseline {
		switch {
		case instant == nil:
			// Nothing instantly available at this resolution: the uncached
			// choice stays (the debrid service prepares it, as before).
			s.logger.Info().Msgf("autoselect: Kept %s (%s); no release with it is ready on the debrid service",
				winner.Name, waiting.score.label(s.rules.langs))
			s.releaseLinks(list, nil)
			s.updateCandidateStatus(ctx, winner.Name, "selected")
			return chosen
		case o.WaitForLanguage:
			if r := s.resolveWaiting(ctx, waiting, resolve, perCandidate); r != nil {
				r.Fallback = instant.res
				r.WaitLanguage = languageName(s.rules.langs, waiting.score.lang)
				msg := fmt.Sprintf("%s release %q isn't ready on %s (not cached); waiting for it, falls back to %q (%s) if it isn't ready in time",
					r.WaitLanguage, waiting.torrent.Name, providerLabel(o.ProviderID), instant.torrent.Name, instant.describe(pref, s.rules.langs))
				s.logger.Info().Msg("autoselect: " + msg)
				s.log(msg)
				s.releaseLinks(list, nil)
				s.updateCandidateStatus(ctx, instant.torrent.Name, "skipped")
				s.updateCandidateStatus(ctx, waiting.torrent.Name, "selected")
				return r
			}
			s.logger.Info().Msgf("autoselect: Could not find the episode file of %s release %q, starting %q instead",
				languageName(s.rules.langs, waiting.score.lang), waiting.torrent.Name, instant.torrent.Name)
		default:
			msg := fmt.Sprintf("%s release %q isn't ready on %s (not cached); started %q %s instead (profile order: %s)",
				languageName(s.rules.langs, waiting.score.lang), waiting.torrent.Name, providerLabel(o.ProviderID), instant.torrent.Name, pref.withLanguage(instant, s.rules.langs), pref.order(s.rules.langs))
			s.logger.Info().Msg("autoselect: " + msg)
			s.log(msg)
			if o.OnProgress != nil {
				o.OnProgress(pref.notReadyNote(waiting.score.lang, instant, s.rules.langs))
			}
		}
	}

	s.releaseLinks(list, picked)
	if stopReason != "" {
		s.logger.Info().Msgf("autoselect: Stopped checking track languages (%s)", stopReason)
	}
	winnerDesc := first.describe(pref, s.rules.langs)
	checked := reached
	bestScore := trackScore{}
	if picked != nil && picked.score.value > 0 {
		bestScore = picked.score
	}
	// The log says what was found, never the preference in its place.
	switch {
	case result != chosen:
		msg := fmt.Sprintf("Picked %s (%s)", result.OriginalTorrent.Name, bestScore.hasLabel(s.rules.langs))
		short := ""
		if !(picked.confirmed() && bestScore.value >= top.value) {
			short = fmt.Sprintf("; no checked candidate has %s (%d checked)", top.label(s.rules.langs), checked)
		}
		s.logger.Info().Msgf("autoselect: %s over %s (%s)%s", msg, winner.Name, winnerDesc, short)
		s.log(msg + short)
		s.updateCandidateStatus(ctx, winner.Name, "skipped")
		s.updateCandidateStatus(ctx, result.OriginalTorrent.Name, "selected")
	case bestScore.value >= top.value && first.confirmed():
		s.logger.Info().Msgf("autoselect: Kept %s (has %s)", winner.Name, bestScore.label(s.rules.langs))
		s.updateCandidateStatus(ctx, winner.Name, "selected")
	case bestScore.value > 0 && !first.confirmed():
		s.logger.Info().Msgf("autoselect: Kept %s (%s)", winner.Name, bestScore.label(s.rules.langs))
		s.updateCandidateStatus(ctx, winner.Name, "selected")
	default:
		s.logger.Info().Msgf("autoselect: No checked candidate has %s (%d checked), keeping %s (%s)",
			top.label(s.rules.langs), checked, winner.Name, winnerDesc)
		s.updateCandidateStatus(ctx, winner.Name, "selected")
	}
	return result
}

// mustProbeAgain tells whether a cache hit lacks what this auto-select needs, so the header is
// read again and the new result replaces the entry: the length (an entry older than v3) when the
// "same work?" check needs it, the video track (older than v4, #100) when the device ranking does.
// Without the second, such hits stayed "fit unknown" for their whole TTL, never ended the search
// early, and every auto-select probed its full budget.
func mustProbeAgain(tr *trackprobe.Tracks, o *TrackProbeOptions, idc *identityCheck) bool {
	if tr.NotMatroska {
		return false
	}
	return (tr.DurationUnknown && idc.lengthCheck()) || (tr.VideoUnknown && o.Fit != nil)
}

// probeFuncs returns the header reader and the episode-file finder of the options (the defaults
// unless a test set them).
func (s *AutoSelect) probeFuncs(media *anilist.CompleteAnime, episodeNumber int, o *TrackProbeOptions, debridClient debrid.Provider) (
	func(ctx context.Context, link string) (*trackprobe.Tracks, error),
	func(ctx context.Context, t *hibiketorrent.AnimeTorrent) (*Result, error),
) {
	probe := o.Probe
	if probe == nil {
		probe = func(ctx context.Context, link string) (*trackprobe.Tracks, error) {
			tr, _, err := trackprobe.ProbeURL(ctx, link, trackprobe.Options{Languages: s.rules.langs})
			return tr, err
		}
	}
	resolve := o.resolve
	if resolve == nil {
		resolve = func(ctx context.Context, t *hibiketorrent.AnimeTorrent) (*Result, error) {
			ext, ok := s.torrentRepository.GetAnimeProviderExtension(t.Provider)
			if !ok {
				return nil, fmt.Errorf("provider not found")
			}
			return s.selectFileFromDebrid(ctx, media, episodeNumber, t, ext, debridClient)
		}
	}
	return probe, resolve
}

// checkLength reads a candidate's header for its length before it is picked (Garceslab Anime,
// identity.go), within what is left of the probe budget. Afterwards the candidate's length is
// known or marked as unreadable, so it is never checked twice.
func (s *AutoSelect) checkLength(
	ctx context.Context,
	pc *probedCandidate,
	o *TrackProbeOptions,
	probe func(ctx context.Context, link string) (*trackprobe.Tracks, error),
	resolve func(context.Context, *hibiketorrent.AnimeTorrent) (*Result, error),
	gate *paceGate,
	perCandidate time.Duration,
) {
	idc := o.identity
	if left := idc.timeLeft(); left > 0 {
		cctx, cancel := context.WithTimeout(ctx, min(perCandidate, left))
		stop := s.probeCandidate(ctx, cctx, cctx, pc, o, probe, resolve, gate)
		cancel()
		if stop == "rate limited" || isRateLimited(pc.err) {
			idc.stopProbes()
		}
	}
	if idc.needsLength(pc.torrent.InfoHash) {
		idc.noteProbeFailed(pc.torrent.InfoHash)
	}
}

// probeCandidate finds the file of a candidate and reads its tracks (from the
// cache when it can). It returns "rate limited" when probing must end. It runs
// in its own goroutine and only writes pc (read once its result is in).
func (s *AutoSelect) probeCandidate(
	ctx, cctx, parent context.Context,
	pc *probedCandidate,
	o *TrackProbeOptions,
	probe func(ctx context.Context, link string) (*trackprobe.Tracks, error),
	resolve func(context.Context, *hibiketorrent.AnimeTorrent) (*Result, error),
	gate *paceGate,
) string {
	t := pc.torrent
	began := time.Now()
	// ended records why a candidate stopped without tracks: its own limit,
	// the time budget, or a failure.
	ended := func() {
		pc.elapsed = time.Since(began)
		if parent.Err() != nil {
			pc.cutOff = true
		} else if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			pc.timeout = true
		}
	}
	defer func() { pc.elapsed = time.Since(began) }()

	if pc.res == nil {
		pc.stage = "finding the episode file"
		r, err := resolveWithin(cctx, resolve, t)
		if err != nil && isRateLimited(err) {
			s.updateCandidateStatus(ctx, t.Name, "waiting")
			return "rate limited"
		}
		if err != nil || r == nil || r.DebridTorrent == nil {
			ended()
			s.logger.Debug().Str("name", t.Name).Msg("autoselect: Could not find the episode file of a probe candidate")
			s.updateCandidateStatus(ctx, t.Name, "skipped")
			pc.err = fmt.Errorf("episode file not found")
			if err != nil {
				pc.err = err
			}
			return ""
		}
		pc.res = r
	}

	filePath := debridFilePath(pc.res)
	key := trackprobe.Key(o.ProviderID, t.InfoHash, filePath)
	idc := o.identity
	if tr, ok := o.cacheGet(key); ok && !mustProbeAgain(tr, o, idc) {
		pc.tracks, pc.probed = tr, true
		if tr.NotMatroska || tr.DurationUnknown {
			idc.noteProbeFailed(t.InfoHash)
		} else {
			idc.noteProbe(t.InfoHash, tr.DurationMs)
		}
		return ""
	}
	// Garceslab Anime: an entry older than v3 has no length; when the "same work?" check needs
	// it, the header is read again and the v3 result replaces the entry.
	if !strings.EqualFold(path.Ext(filePath), ".mkv") {
		pc.tracks, pc.probed = &trackprobe.Tracks{NotMatroska: true}, true
		idc.noteProbeFailed(t.InfoHash)
		return ""
	}
	defer func() {
		// A probe cancelled because another candidate already won wasn't a real try.
		if pc.err != nil && !errors.Is(pc.err, context.Canceled) {
			idc.noteProbeFailed(t.InfoHash)
		}
	}()
	// Link requests at least pace apart, also when candidates run side by side.
	pc.stage = "waiting for its turn"
	if err := gate.wait(cctx); err != nil {
		pc.err = err
		ended()
		return ""
	}
	pc.tracks, pc.link, pc.err = s.probeOne(cctx, o, probe, t, pc.res, &pc.stage)
	if pc.err != nil {
		ended()
		pc.tracks = nil
		return ""
	}
	if pc.tracks == nil {
		return ""
	}
	pc.probed = true
	if pc.tracks.NotMatroska {
		idc.noteProbeFailed(t.InfoHash)
	} else {
		idc.noteProbe(t.InfoHash, pc.tracks.DurationMs)
	}
	if !pc.tracks.NotMatroska {
		// One line per probe (cache hits don't log): the file name only,
		// never the link (debrid links carry tokens).
		s.logger.Info().
			Str("file", path.Base(filePath)).
			Str("tracks", trackprobe.CodecSummary(pc.tracks.Subtitles)).
			Str("audio", trackprobe.CodecSummary(pc.tracks.Audio)).
			Int64("lengthMs", pc.tracks.DurationMs).
			Int64("ms", time.Since(began).Milliseconds()).
			Msg("trackprobe > Subtitle tracks")
	}
	if err := o.cachePut(key, pc.tracks); err != nil {
		s.logger.Debug().Err(err).Msg("autoselect: Could not cache probe result")
	}
	return ""
}

// paceGate keeps link requests at least pace apart across the candidates
// that run side by side (the debrid API's rate limit).
type paceGate struct {
	mu   sync.Mutex
	pace time.Duration
	next time.Time
}

// wait reserves the next slot and waits for it (or for ctx to end).
func (g *paceGate) wait(ctx context.Context) error {
	g.mu.Lock()
	now := time.Now()
	at := now
	if g.next.After(at) {
		at = g.next
	}
	g.next = at.Add(g.pace)
	g.mu.Unlock()
	if d := at.Sub(now); d > 0 {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}

// resolveWaiting finds the episode file of the uncached release to wait for.
// Its file list may need the debrid service's (slower) swarm lookup.
func (s *AutoSelect) resolveWaiting(ctx context.Context, pc *probedCandidate, resolve func(context.Context, *hibiketorrent.AnimeTorrent) (*Result, error), perCandidate time.Duration) *Result {
	if pc.res != nil {
		return pc.res
	}
	rctx, cancel := context.WithTimeout(ctx, max(perCandidate, DefaultUncachedResolveTimeout))
	defer cancel()
	r, err := resolveWithin(rctx, resolve, pc.torrent)
	if errors.Is(err, debrid.ErrFileListUnavailable) {
		// Garceslab Anime: the service couldn't read the release's file list without adding
		// it (often the case for a fresh release); the stream start adds it and chooses the
		// file from the account, within the same wait limit.
		s.logger.Debug().Str("error", err.Error()).Msgf("autoselect: File list of %q not available yet, it will be read after adding the release", pc.torrent.Name)
		return pendingFileListResult(pc.torrent)
	}
	if err != nil || r == nil || r.DebridTorrent == nil {
		return nil
	}
	return r
}

// pendingFileListResult is the result for a release whose file list will be read after it is
// added (Result.FileListPending).
func pendingFileListResult(t *hibiketorrent.AnimeTorrent) *Result {
	return &Result{
		DebridTorrent:   &debrid.TorrentInfo{Name: t.Name, Hash: t.InfoHash},
		OriginalTorrent: t,
		FileListPending: true,
	}
}

// releaseLinks frees the probe links, keeping the one of the pick.
func (s *AutoSelect) releaseLinks(list []*probedCandidate, keep *probedCandidate) {
	for _, pc := range list {
		if pc.link != nil && pc.link.Release != nil {
			pc.link.Release(pc == keep)
		}
	}
}

// logProbeSummary writes one INFO line about what was checked, without links.
// A candidate whose tracks couldn't be read says why ("timed out after 8.0s
// getting a link from TorBox") and what its source promises.
func (s *AutoSelect) logProbeSummary(checked, uncached []*probedCandidate, elapsed time.Duration, stopReason string) {
	if len(checked) == 0 && len(uncached) == 0 {
		return
	}
	var parts []string
	timedOut, cutOff := 0, 0
	for _, pc := range checked {
		state := pc.score.label(s.rules.langs)
		switch {
		case pc.rejected():
			state = "another work: " + pc.identWhy
		case pc.confirmed() && pc.score.value <= 0:
			state = "none preferred"
		case pc.stopped:
			state = "not needed (stopped)"
		case pc.timeout || pc.cutOff || pc.err != nil:
			if pc.timeout {
				timedOut++
			}
			if pc.cutOff {
				cutOff++
			}
			state = pc.whyUnknown()
			switch {
			case pc.score.hinted || pc.score.guess != "":
				state += ", " + pc.score.label(s.rules.langs)
			case pc.maybe && pc.unread():
				state += ", multi-subtitle name"
			}
		case pc.score.value < 0:
			state = "unknown"
		}
		// Garceslab Anime (#100): how it plays on the device, when known.
		switch pc.fit {
		case releases.FitDirect:
			state += ", plays as it is"
		case releases.FitRepackaged:
			state += ", repackaged"
		case releases.FitConverted:
			state += ", needs conversion"
		}
		parts = append(parts, fmt.Sprintf("%s: %s", pc.torrent.Name, state))
	}
	for _, pc := range uncached {
		parts = append(parts, fmt.Sprintf("%s: %s, not cached", pc.torrent.Name, pc.hint.label(s.rules.langs)))
	}
	ev := s.logger.Info().
		Int("checked", len(checked)).
		Int("timedOut", timedOut).
		Int("cutOff", cutOff).
		Int("uncachedWithLanguage", len(uncached)).
		Int64("ms", elapsed.Milliseconds())
	if stopReason != "" {
		ev = ev.Str("stopped", stopReason)
	}
	ev.Msg("autoselect: Track check summary: " + strings.Join(parts, "; "))
}

// providerLabel names the debrid service in the logs: never by its name, whichever it is (the
// owner's logs are shared when asking for help; #100's privacy check greps them for the names).
func providerLabel(string) string {
	return "the debrid service"
}

// languageName is the English name of a canonical key ("Spanish").
func languageName(langs *trackprobe.Languages, key string) string {
	name, _ := langs.LanguageName(key)
	return name
}

// order is the profile's subtitle order for logs: "spa > eng".
func (p TrackPreference) order(langs *trackprobe.Languages) string {
	codes := make([]string, 0, len(p.Subtitles))
	for _, l := range p.Subtitles {
		codes = append(codes, langs.Code3(l))
	}
	return strings.Join(codes, " > ")
}

// withLanguage says what the started release has, for the "not ready" log:
// "with English subtitles", "with Spanish subtitles (by name)", "without
// Spanish or English subtitles".
func (p TrackPreference) withLanguage(pc *probedCandidate, langs *trackprobe.Languages) string {
	if pc.score.value > 0 {
		what := "subtitles"
		if pc.score.dub {
			what = "dub"
		}
		s := fmt.Sprintf("with %s %s", languageName(langs, pc.score.lang), what)
		if pc.score.hinted {
			s += " (by name)"
		}
		return s
	}
	names := make([]string, 0, len(p.Subtitles))
	for _, l := range p.Subtitles {
		names = append(names, languageName(langs, l))
	}
	if pc.confirmed() {
		return "without " + strings.Join(names, " or ") + " subtitles"
	}
	return "(subtitle languages unknown)"
}

// notReadyNote is the short text for the requesting device: "Spanish not
// ready yet, playing with English".
func (p TrackPreference) notReadyNote(lang string, instant *probedCandidate, langs *trackprobe.Languages) string {
	if instant.score.value > 0 && !instant.score.dub {
		return fmt.Sprintf("%s not ready yet, playing with %s", languageName(langs, lang), languageName(langs, instant.score.lang))
	}
	return fmt.Sprintf("%s not ready yet, playing another release", languageName(langs, lang))
}

// resolveWithin runs resolve but gives up when ctx ends (the debrid file
// lookup doesn't take a context).
func resolveWithin(ctx context.Context, resolve func(context.Context, *hibiketorrent.AnimeTorrent) (*Result, error), t *hibiketorrent.AnimeTorrent) (*Result, error) {
	type out struct {
		r   *Result
		err error
	}
	ch := make(chan out, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				ch <- out{err: fmt.Errorf("resolve panicked")}
			}
		}()
		r, err := resolve(ctx, t)
		ch <- out{r, err}
	}()
	select {
	case o := <-ch:
		return o.r, o.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// probeOne gets a link to the file and reads its header within ctx.
func (s *AutoSelect) probeOne(
	ctx context.Context,
	o *TrackProbeOptions,
	probe func(ctx context.Context, link string) (*trackprobe.Tracks, error),
	t *hibiketorrent.AnimeTorrent,
	res *Result,
	stage *string,
) (*trackprobe.Tracks, *debrid.CachedFileLink, error) {
	*stage = "getting a link from " + providerLabel(o.ProviderID)
	link, err := o.Linker.CachedFileLink(ctx, debrid.CachedFileLinkOptions{
		MagnetLink: t.MagnetLink,
		InfoHash:   t.InfoHash,
		FileId:     res.DebridFileID,
	})
	if err != nil {
		return nil, nil, err
	}
	*stage = "reading the file header"
	tr, err := probe(ctx, link.URL)
	return tr, link, err
}

func debridFilePath(res *Result) string {
	if res == nil || res.DebridTorrent == nil {
		return ""
	}
	for _, f := range res.DebridTorrent.Files {
		if f.ID == res.DebridFileID {
			if f.Path != "" {
				return f.Path
			}
			return f.Name
		}
	}
	return res.DebridFileID
}

func isRateLimited(err error) bool {
	return errors.Is(err, debrid.ErrRateLimited) || errors.Is(err, trackprobe.ErrRateLimited)
}

func durationOr(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}
