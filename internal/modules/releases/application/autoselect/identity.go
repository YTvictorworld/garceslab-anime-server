package autoselect

// Garceslab Anime: "is it the same work?" check of auto-select.
//
// Providers match releases by title and SxxEyy, and a title is not a work: a search for Yu Yu
// Hakusho (1992 anime, 112 episodes of 24 min) also returns the 2023 Netflix live-action series of
// the same name (5 episodes of ~50 min). Before this check, a live-action episode with Spanish
// subtitles beat the anime because of the profile's subtitle language. The check runs before the
// language preferences, and the language never rescues a release it rejected.
//
// Each candidate gets one of four verdicts, from these layers (in this order):
//
//  1. Source: an anime-only provider or indexer (Nyaa, nekoBT, AnimeTosho, …) or an anime streaming
//     service (Crunchyroll, HIDIVE, … from the provider or a WEB name) confirms the work.
//  2. Name: words that mark a live action ("Live Action", "JDrama", "Dorama", "(Drama)") reject
//     the release, and so does a year of another work: for a movie, any year but its own (±1);
//     for a series, a year after its run (earlier years are the franchise's first year in
//     Sonarr names, "Spy x Family (2022) - S03E01").
//  3. Length (series only: TV, TV_SHORT, ONA, OVA): the video's length, from the provider or the MKV
//     header (track probe), compared with AniList's episode length (±35 %). A fit confirms, a
//     misfit rejects. Movies skip it: an anime film and its live-action film are both ~2 h.
//  4. Pack range (series only): a pack "S01E01-05" of a finished show whose episode count and
//     seasons can't make a 5-episode season is suspicious: ranked below every other candidate.
//
// Rejected candidates are never auto-picked. Confirmed ones rank above unknown ones, which rank
// above suspicious ones; within each group the usual ranking (resolution, cache, language) holds.
// Rejection signals win over a trusted source, except the length: a long first or last episode
// from an anime-only source is a double-length premiere, not another show.
//
// See docs/features/subtitle-autoselect.md ("Is it the same work?").

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/5rahim/habari"
	"github.com/rs/zerolog"
)

// ErrOnlyOtherWorks: every release found belongs to another work with the same name. The text is
// shown on the TV as it is, so it uses everyday words.
var ErrOnlyOtherWorks = errors.New("only videos of a different show with the same name were found (for example a live-action series), so nothing was played. Choose a release by hand")

// durationTolerance is how far a video's length may be from AniList's episode length. Anime TV
// episodes are 23-25 min for AniList's "24"; recap-less or credit-less edits and ONA/OVA averages
// vary by up to ~25 %. A same-named live action runs about twice as long (45-60 min for a
// 24-min anime), so ±35 % keeps every normal episode and rejects those (24 min → 15.6-32.4 min).
const durationTolerance = 0.35

type identity int

const (
	identityUnknown identity = iota // the zero value: nothing known
	identityRejected
	identitySuspicious
	identityConfirmed
)

func (i identity) String() string {
	switch i {
	case identityRejected:
		return "another work"
	case identitySuspicious:
		return "suspicious"
	case identityConfirmed:
		return "same work"
	}
	return "unknown"
}

// workRef is what AniList says about the requested work.
type workRef struct {
	movie      bool
	series     bool // TV, TV_SHORT, ONA, OVA: the length check applies
	startYear  int
	endYear    int // AniList's end year (0: airing or unknown)
	episodeMin int // AniList's episode length in minutes (0: no length check)
	episodes   int // AniList's episode count (0: unknown)
	finished   bool
	episode    int
	titleYears map[int]bool // years that are part of a title ("Tokyo 2020")
}

func newWorkRef(media *anilist.CompleteAnime, episode int) *workRef {
	if media == nil {
		return nil
	}
	w := &workRef{episode: episode, titleYears: map[int]bool{}}
	if f := media.GetFormat(); f != nil {
		switch *f {
		case anilist.MediaFormatMovie:
			w.movie = true
		case anilist.MediaFormatTv, anilist.MediaFormatTvShort, anilist.MediaFormatOna, anilist.MediaFormatOva:
			w.series = true
		}
	}
	if sd := media.GetStartDate(); sd != nil && sd.Year != nil {
		w.startYear = *sd.Year
	}
	if d := media.GetDuration(); w.series && d != nil && *d > 0 {
		w.episodeMin = *d
	}
	if n := media.GetEpisodes(); n != nil {
		w.episodes = *n
	}
	if st := media.GetStatus(); st != nil && *st == anilist.MediaStatusFinished {
		w.finished = true
	}
	if ed := media.GetEndDate(); ed != nil && ed.Year != nil && w.finished {
		w.endYear = *ed.Year
	}
	for _, title := range media.GetAllTitlesDeref() {
		for _, tok := range tokenizeName(title) {
			if y, ok := yearToken(tok.word); ok {
				w.titleYears[y] = true
			}
		}
	}
	return w
}

// lengthCheck tells whether the video length says anything about the work.
func (w *workRef) lengthCheck() bool {
	return w != nil && w.series && w.episodeMin > 0
}

// fits tells whether a length (minutes) fits AniList's episode length.
func (w *workRef) fits(minutes float64) bool {
	ref := float64(w.episodeMin)
	return minutes >= ref*(1-durationTolerance) && minutes <= ref*(1+durationTolerance)
}

// lenientEpisode: first and last episodes are often double-length (premieres, finales), so a
// misfit there only rejects when another release of the same episode fits.
func (w *workRef) lenientEpisode() bool {
	return w.episode <= 1 || (w.episodes > 0 && w.episode >= w.episodes)
}

// The functions below build the word lists and regular expressions of the check; NewNameRules
// calls them once (NameRules).

// Sources that only carry anime. Keys are lowercase words of the provider ID, the indexer or the
// streaming service ("Torrentio|NyaaSi" → "torrentio", "nyaasi").

func animeServices() map[string]bool {
	return map[string]bool{
		"crunchyroll": true, "hidive": true, "funimation": true, "wakanim": true, "adn": true,
		"animedigitalnetwork": true, "animelab": true,
	}
}

// Short service tags of WEB release names ("CR WEB-DL", "HIDI WEB").
func animeServiceTags() map[string]string {
	return map[string]string{
		"cr": "Crunchyroll", "crunchyroll": "Crunchyroll", "hidi": "HIDIVE", "hidive": "HIDIVE",
		"funi": "Funimation", "funimation": "Funimation", "adn": "ADN", "wkn": "Wakanim", "wakanim": "Wakanim",
	}
}

func animeOnlyProviders() map[string]bool {
	return map[string]bool{"nyaa": true, "nyaa-non-eng": true, "animetosho": true, "seadex": true, "nekobt": true}
}

func animeOnlyIndexers() map[string]bool {
	return map[string]bool{
		"nyaa": true, "nyaasi": true, "nekobt": true, "animetosho": true, "anidex": true,
		"tokyotosho": true, "animebytes": true, "seadex": true, "acgrip": true,
	}
}

func wordRe() *regexp.Regexp {
	return regexp.MustCompile(`[a-z0-9]+`)
}

// The part of a name before the first episode, season or resolution marker holds the title
// and its year; what follows can be an episode title ("The Year 2000").
func nameMarkerRe() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(^|[^a-z0-9])(s\d{1,2}(e\d{1,4})?|e\d{2,4}|\d{3,4}p|\d{1,2}x\d{2,4})([^a-z0-9]|$)`)
}

func dramaBracketRe() *regexp.Regexp {
	return regexp.MustCompile(`(?i)[(\[]\s*drama\s*[)\]]`)
}

// sourceLabel names the trusted anime source of a release, or "".
func (r *NameRules) sourceLabel(t *hibiketorrent.AnimeTorrent) string {
	if t == nil {
		return ""
	}
	r = r.orNew()
	if r.animeOnlyProviders[strings.ToLower(t.Provider)] {
		return "provider " + t.Provider
	}
	wordRe, animeServices := r.word, r.animeServices
	for _, w := range wordRe.FindAllString(strings.ToLower(t.Indexer), -1) {
		if r.animeOnlyIndexers[w] {
			return "indexer " + t.Indexer
		}
	}
	if n := strings.ToLower(t.Network); n != "" {
		joined := strings.Join(wordRe.FindAllString(n, -1), "")
		if animeServices[joined] {
			return "service " + t.Network
		}
		for _, w := range wordRe.FindAllString(n, -1) {
			if animeServices[w] {
				return "service " + t.Network
			}
		}
	}
	tokens := tokenizeName(t.Name)
	web := false
	webTokens := r.webTokens
	for _, tok := range tokens {
		if webTokens[tok.word] {
			web = true
			break
		}
	}
	if web {
		animeServiceTags := r.animeServiceTags
		for _, tok := range tokens {
			if s, ok := animeServiceTags[tok.word]; ok {
				return s + " release"
			}
		}
	}
	return ""
}

// liveActionName tells whether a name says it's a live action. Most live-action names don't, so
// this only ever rejects.
func (r *NameRules) liveActionName(name string) bool {
	tokens := tokenizeName(name)
	for i, tok := range tokens {
		switch tok.word {
		case "liveaction", "jdrama", "dorama":
			return true
		case "live":
			if i+1 < len(tokens) && tokens[i+1].word == "action" {
				return true
			}
		}
	}
	return r.orNew().dramaBracket.MatchString(name)
}

// yearToken returns a release year (1950 … next year) in a word.
func yearToken(word string) (int, bool) {
	if len(word) != 4 {
		return 0, false
	}
	y, err := strconv.Atoi(word)
	if err != nil || y < 1950 || y > time.Now().Year()+1 {
		return 0, false
	}
	return y, true
}

// nameYears returns the years in the title part of a name (before the first episode, season or
// resolution marker), leaving out years that are part of the work's titles and dates
// ("2024.01.05").
func (w *workRef) nameYears(r *NameRules, name string) []int {
	head := name
	if loc := r.orNew().nameMarker.FindStringIndex(name); loc != nil {
		head = name[:loc[0]]
	}
	tokens := tokenizeName(head)
	var out []int
	for i, tok := range tokens {
		y, ok := yearToken(tok.word)
		if !ok || w.titleYears[y] {
			continue
		}
		if i+2 < len(tokens) && isDatePart(tokens[i+1].word, 12) && isDatePart(tokens[i+2].word, 31) {
			continue
		}
		out = append(out, y)
	}
	return out
}

func isDatePart(word string, maxValue int) bool {
	if len(word) != 2 {
		return false
	}
	n, err := strconv.Atoi(word)
	return err == nil && n >= 1 && n <= maxValue
}

// yearVerdict compares the years in a name with the work's dates: +1 confirms, -1 rejects
// ("year 2023 in the name, the anime ran 1992-1995"), 0 says nothing. earlier lists the years
// of a series' name that are before its start: they are only accepted when they are a year of
// its franchise (identityCheck.earlierYears).
//
// A movie is one date: a year outside its start year ±1 rejects ("Bleach.2018" for a 2006
// film). A series runs over years:
//   - its own start year ±1 confirms;
//   - a year inside its run (start-1 … end+1, or next year while it airs) says nothing;
//   - a year after its run rejects: a later remake or live action of a finished anime
//     ("Hunter x Hunter (2011)" for the 1999-2001 series);
//   - an earlier year is returned in earlier: Sonarr/TVDB names carry the franchise's first
//     year ("Spy x Family (2022) - S03E01" for Season 3, 2025), but an earlier year can also be
//     the original of a remake ("Hunter x Hunter (1999)" for the 2011 series), and both come
//     from anime sources with the same episode length; only AniList's relations tell them apart.
//
// A live action that came out while the anime still airs (One Piece 2023) passes this rule; the
// length check rejects it.
func (w *workRef) yearVerdict(r *NameRules, name string) (verdict int, why string, earlier []int) {
	if w.startYear == 0 {
		return 0, "", nil
	}
	years := w.nameYears(r, name)
	if len(years) == 0 {
		return 0, "", nil
	}
	for _, y := range years {
		if y >= w.startYear-1 && y <= w.startYear+1 {
			return 1, fmt.Sprintf("year %d", y), nil
		}
	}
	if w.movie {
		return -1, fmt.Sprintf("year %d in the name, the film is from %d", years[0], w.startYear), nil
	}
	last := w.endYear
	if last == 0 {
		last = time.Now().Year() // still airing (or no end date): up to now
	}
	for _, y := range years {
		if y > last+1 {
			return -1, fmt.Sprintf("year %d in the name, the anime ran %d-%d", y, w.startYear, last), nil
		}
		if y < w.startYear-1 {
			earlier = append(earlier, y)
		}
	}
	return 0, "", earlier
}

// packRange returns the range of a pack name that starts at episode 1 ("S01e01-05" → 5).
func packRange(name string) (season, last int, ok bool) {
	m := habari.Parse(name)
	if len(m.SeasonNumber) > 0 {
		season, _ = strconv.Atoi(m.SeasonNumber[0])
	}
	if len(m.EpisodeNumber) != 2 {
		return season, 0, false
	}
	first, err1 := strconv.Atoi(m.EpisodeNumber[0])
	last, err2 := strconv.Atoi(m.EpisodeNumber[1])
	if err1 != nil || err2 != nil || first != 1 || last < 2 {
		return season, 0, false
	}
	return season, last, true
}

// identityCheck holds one search's verdicts and the video lengths learned so far.
type identityCheck struct {
	ref *workRef
	// seasonSizes returns the episode counts of the metadata's seasons (for the pack rule); it
	// is only called for a pack name.
	seasonSizes func() map[int]bool
	// franchise loads the years of the series' franchise from AniList (nil: not available); it is
	// only called for a name with a year before the series' start.
	franchise func() (*franchise, error)
	logger    *zerolog.Logger
	// rules read the release names (nil: built for each call, as in tests).
	rules *NameRules
	// deadline bounds the probes the check adds (the subtitle step's budget, 10 s + 5 s).
	deadline time.Time

	mu        sync.Mutex
	minutes   map[string]float64 // info hash → known length (provider or MKV header)
	tried     map[string]bool    // info hash → the header was read for its length (or failed)
	sizes     map[int]bool
	sizesDone bool
	fr        *franchise
	frErr     error
	frDone    bool
	contested bool // a candidate was rejected or is suspicious: another work is in the results
	noProbes  bool // the debrid service or a file host answered 429: no more header reads
}

func newIdentityCheck(ref *workRef, seasonSizes func() map[int]bool) *identityCheck {
	return &identityCheck{ref: ref, seasonSizes: seasonSizes, minutes: map[string]float64{}, tried: map[string]bool{}}
}

// active tells whether the check can say anything.
func (c *identityCheck) active() bool {
	return c != nil && c.ref != nil
}

// lengthCheck tells whether video lengths count.
func (c *identityCheck) lengthCheck() bool {
	return c.active() && c.ref.lengthCheck()
}

// noteProvider records the lengths the provider gave (single-episode releases only: a pack's
// length says nothing about one episode).
func (c *identityCheck) noteProvider(torrents []*hibiketorrent.AnimeTorrent) {
	if !c.lengthCheck() {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range torrents {
		if t != nil && t.DurationMs > 0 && !t.IsBatch && t.InfoHash != "" {
			c.minutes[t.InfoHash] = float64(t.DurationMs) / 60000
		}
	}
}

// noteProbe records what a header read gave for a release (ms 0: no length in the header).
func (c *identityCheck) noteProbe(hash string, ms int64) {
	if !c.lengthCheck() || hash == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tried[hash] = true
	if ms > 0 {
		c.minutes[hash] = float64(ms) / 60000
	}
}

// noteProbeFailed records that the header of a release couldn't be read for its length.
func (c *identityCheck) noteProbeFailed(hash string) {
	if !c.lengthCheck() || hash == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tried[hash] = true
}

// needsLength tells whether a release's length is unknown and nobody tried to read it yet.
func (c *identityCheck) needsLength(hash string) bool {
	if !c.lengthCheck() || hash == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, known := c.minutes[hash]
	return !known && !c.tried[hash]
}

// timeLeft is what remains of the probe budget (0 after a 429).
func (c *identityCheck) timeLeft() time.Duration {
	if c == nil || c.deadline.IsZero() {
		return 0
	}
	c.mu.Lock()
	stopped := c.noProbes
	c.mu.Unlock()
	if stopped {
		return 0
	}
	return time.Until(c.deadline)
}

// stopProbes ends the header reads of the check (rate limited).
func (c *identityCheck) stopProbes() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.noProbes = true
	c.mu.Unlock()
}

func (c *identityCheck) isContested() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.contested
}

// franchiseYears returns the franchise of the series (loaded once per search), or nil when
// AniList's relations aren't available.
func (c *identityCheck) franchiseYears() *franchise {
	c.mu.Lock()
	if c.frDone {
		defer c.mu.Unlock()
		return c.fr
	}
	c.mu.Unlock()
	var f *franchise
	err := errors.New("no AniList client")
	if c.franchise != nil {
		f, err = c.franchise()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.frDone {
		c.frDone = true
		if err != nil {
			f = nil
			if c.logger != nil {
				// Once per search: earlier years are then accepted, as before the check.
				c.logger.Info().Str("error", err.Error()).Msg("autoselect: Could not load the AniList relations for the same-work check, accepting earlier years in release names")
			}
		}
		c.fr, c.frErr = f, err
	}
	return c.fr
}

// earlierYears decides a series' name whose years are before its start: accepted when one is
// the start year (±1) of an entry reachable through PREQUEL/PARENT relations (the franchise's
// first year in a Sonarr name), rejected otherwise ("Hunter x Hunter (1999)" for the 2011
// series, an ALTERNATIVE version). Without AniList's relations they are accepted (the reason is
// logged once). It returns the rejection's reason, or "".
func (c *identityCheck) earlierYears(earlier []int) string {
	f := c.franchiseYears()
	if f == nil {
		return ""
	}
	for _, y := range earlier {
		if f.isFranchiseYear(y) {
			return ""
		}
	}
	y := earlier[0]
	if title := f.alternativeTitle(y); title != "" {
		return fmt.Sprintf("year %d is %s, another version of this anime", y, title)
	}
	return fmt.Sprintf("year %d in the name, before this anime (%d) and not a year of its earlier seasons", y, c.ref.startYear)
}

func (c *identityCheck) packSizes() map[int]bool {
	c.mu.Lock()
	if c.sizesDone {
		defer c.mu.Unlock()
		return c.sizes
	}
	c.mu.Unlock()
	var sizes map[int]bool
	if c.seasonSizes != nil {
		sizes = c.seasonSizes()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sizes, c.sizesDone = sizes, true
	return sizes
}

// verdict decides whether a release is the requested work, with a short reason for logs.
func (c *identityCheck) verdict(t *hibiketorrent.AnimeTorrent) (identity, string) {
	if !c.active() || t == nil {
		return identityUnknown, ""
	}
	v, why := c.decide(t)
	if v == identityRejected || v == identitySuspicious {
		c.mu.Lock()
		c.contested = true
		c.mu.Unlock()
	}
	return v, why
}

func (c *identityCheck) decide(t *hibiketorrent.AnimeTorrent) (identity, string) {
	w := c.ref
	r := c.rules.orNew()
	source := r.sourceLabel(t)

	// Rejections come first and override everything below, the trusted source included: a
	// release from Nyaa with the year of another version ("Hunter x Hunter (1999)" for the 2011
	// series) is another work, and so is one whose length doesn't fit.

	// 2. Name: live-action words, a year of another work.
	if r.liveActionName(t.Name) {
		return identityRejected, "the name says live action"
	}
	year, yearWhy, earlier := w.yearVerdict(r, t.Name)
	if year < 0 {
		return identityRejected, yearWhy
	}
	if len(earlier) > 0 {
		if why := c.earlierYears(earlier); why != "" {
			return identityRejected, why
		}
	}

	// 3. Length (series).
	if c.lengthCheck() {
		c.mu.Lock()
		minutes, known := c.minutes[t.InfoHash]
		otherFits := false
		for h, m := range c.minutes {
			if h != t.InfoHash && w.fits(m) {
				otherFits = true
				break
			}
		}
		c.mu.Unlock()
		if known {
			length := fmt.Sprintf("%.0f min", math.Round(minutes))
			switch {
			case w.fits(minutes):
				return identityConfirmed, fmt.Sprintf("%s, the anime's episodes are %d min", length, w.episodeMin)
			case source != "" && w.lenientEpisode():
				return identityConfirmed, fmt.Sprintf("%s (a long first or last episode), from %s", length, source)
			case w.lenientEpisode() && !otherFits:
				// Nothing fits yet: a double-length premiere or finale looks the same.
				return identityUnknown, fmt.Sprintf("%s, the anime's episodes are %d min (a long first or last episode?)", length, w.episodeMin)
			default:
				return identityRejected, fmt.Sprintf("%s, the anime's episodes are %d min", length, w.episodeMin)
			}
		}
	}

	// 1. Source.
	if source != "" {
		return identityConfirmed, "from " + source
	}
	if year > 0 {
		return identityConfirmed, yearWhy
	}

	// 4. Pack range (series).
	if w.series && !w.movie {
		if why := c.suspiciousPack(t.Name); why != "" {
			return identitySuspicious, why
		}
	}
	return identityUnknown, ""
}

// suspiciousPack: a pack from episode 1 to N of a finished show with more than N episodes, where
// no season of the episode metadata has N episodes. "S01e01-05" of Yu Yu Hakusho (112 episodes)
// is the 5-episode live action. Partial batches exist (the first 6 episodes of a 12-episode
// show), and an airing show's packs are always partial, so it is only suspicious (ranked below
// every other release, still picked when nothing else is left), never rejected, and only for a
// finished show.
func (c *identityCheck) suspiciousPack(name string) string {
	w := c.ref
	if !w.finished || w.episodes <= 0 {
		return ""
	}
	_, last, ok := packRange(name)
	if !ok || last >= w.episodes {
		return ""
	}
	if c.packSizes()[last] {
		return ""
	}
	return fmt.Sprintf("a pack of %d episodes, the anime has %d", last, w.episodes)
}

// seasonSizesFrom counts the main episodes of each season of the episode metadata.
func seasonSizesFrom(meta *metadata.AnimeMetadata) map[int]bool {
	if meta == nil {
		return nil
	}
	counts := map[int]int{}
	for key, ep := range meta.Episodes {
		if _, err := strconv.Atoi(key); err != nil || ep == nil || ep.SeasonNumber <= 0 {
			continue
		}
		counts[ep.SeasonNumber]++
	}
	out := map[int]bool{}
	for _, n := range counts {
		out[n] = true
	}
	return out
}

// tier orders candidates: confirmed, unknown, suspicious. verifiable (an unknown, cached release
// whose length can still be read before it is picked) ranks with confirmed ones: it is checked
// before it is picked, and only falls back when its length can't be read.
func tierOf(v identity, verifiable bool) int {
	switch {
	case v == identityConfirmed || (v == identityUnknown && verifiable):
		return 3
	case v == identityUnknown:
		return 2
	case v == identitySuspicious:
		return 1
	}
	return 0
}

// rankByIdentity drops the releases of another work and, for a movie or when the results show
// signs of another work, orders the rest by tier, keeping the usual order within each tier.
// cached says which releases the debrid service has (nil in torrent mode); a cached release with
// an unknown length ranks as confirmed when canProbe (it is checked before it is picked).
func (s *AutoSelect) rankByIdentity(ctx context.Context, c *identityCheck, torrents []*hibiketorrent.AnimeTorrent, cached map[string]bool, canProbe bool) []*hibiketorrent.AnimeTorrent {
	if !c.active() || len(torrents) == 0 {
		return torrents
	}
	type ranked struct {
		t    *hibiketorrent.AnimeTorrent
		tier int
	}
	var kept []ranked
	var notes []string
	for _, t := range torrents {
		v, why := c.verdict(t)
		verifiable := canProbe && cached[t.InfoHash] && c.needsLength(t.InfoHash)
		switch v {
		case identityRejected:
			notes = append(notes, fmt.Sprintf("%s: another work (%s)", t.Name, why))
			continue
		case identitySuspicious:
			notes = append(notes, fmt.Sprintf("%s: suspicious (%s)", t.Name, why))
		}
		kept = append(kept, ranked{t: t, tier: tierOf(v, verifiable)})
	}
	// Without any sign of another work in the results (nothing rejected or suspicious), a series
	// keeps the usual order (resolution, cache, quality): its candidates are checked before they
	// are picked anyway. A movie always puts the releases with its year first.
	if c.ref.movie || len(notes) > 0 {
		slices.SortStableFunc(kept, func(a, b ranked) int { return b.tier - a.tier })
	}
	out := make([]*hibiketorrent.AnimeTorrent, len(kept))
	for i, k := range kept {
		out[i] = k.t
	}
	if len(notes) > 0 {
		// One line, names only (no links).
		s.logger.Info().Int("rejected", len(torrents)-len(kept)).
			Msg("autoselect: Same-work check: " + strings.Join(notes, "; "))
		for _, t := range torrents {
			if v, _ := c.verdict(t); v == identityRejected {
				s.updateCandidateStatus(ctx, t.Name, "skipped")
			}
		}
	}
	return out
}

// maxIdentityAlternatives bounds how many other releases verifyPick resolves (each one needs its
// file list from the debrid service) when the pick turned out to be another work or couldn't be
// checked.
const maxIdentityAlternatives = 4

// verifyPick is the last "same work?" check of a debrid auto-select, after the subtitle step
// (which may not run: no language preference, an uncached choice). The pick's length is read
// when it is unknown, the pick is cached and the probe budget isn't spent. Then:
//
//   - the pick is confirmed, or it is unknown and nothing in the results points to another
//     work: it stays;
//   - it is another work, or it is unknown while the results show another work: the first
//     confirmed release of the ranked list replaces it (cached ones of unknown length are read
//     to find out). An unknown pick stays when no confirmed one is found; a rejected pick is
//     replaced by the first release that isn't rejected (unknown, then suspicious ones);
//   - nothing is left: ErrOnlyOtherWorks.
//
// A fallback (#54) that is another work is dropped.
func (s *AutoSelect) verifyPick(
	ctx context.Context,
	media *anilist.CompleteAnime,
	episodeNumber int,
	ranked []*hibiketorrent.AnimeTorrent,
	res *Result,
	cached map[string]bool,
	o *TrackProbeOptions,
	debridClient debrid.Provider,
) (*Result, error) {
	if o == nil || !o.identity.active() || res == nil || res.OriginalTorrent == nil {
		return res, nil
	}
	idc := o.identity
	probe, resolve := s.probeFuncs(media, episodeNumber, o, debridClient)
	gate := &paceGate{pace: durationOr(o.Pace, DefaultProbePace)}
	perCandidate := durationOr(o.PerCandidate, DefaultProbePerCandidate)

	var checked []*probedCandidate
	var kept *probedCandidate
	defer func() { s.releaseLinks(checked, kept) }()
	check := func(t *hibiketorrent.AnimeTorrent, r *Result) (identity, string, *probedCandidate) {
		pc := &probedCandidate{torrent: t, res: r, cached: cached[t.InfoHash]}
		if o.Linker != nil && r != nil && r.DebridTorrent != nil && !r.FileListPending && pc.checkable(idc) {
			s.checkLength(ctx, pc, o, probe, resolve, gate, perCandidate)
			checked = append(checked, pc)
		}
		v, why := idc.verdict(t)
		return v, why, pc
	}

	pick := res.OriginalTorrent
	v, why, pc := check(pick, res)
	if v == identityConfirmed || (v != identityRejected && !idc.isContested()) {
		kept = pc
		s.dropRejectedFallback(idc, res)
		return res, nil
	}

	// Another work, or unknown among results that show another work: look for a better one.
	tried := map[string]bool{pick.InfoHash: true}
	resolved := map[string]*Result{}
	tries := 0
	alternative := func(accept func(identity) bool) (*hibiketorrent.AnimeTorrent, *Result, *probedCandidate) {
		for _, t := range ranked {
			if t == nil || t == pick || (t.InfoHash != "" && t.InfoHash == pick.InfoHash) {
				continue
			}
			tv, _ := idc.verdict(t)
			// A cached release of unknown length may turn out confirmed once read.
			maybe := tv == identityUnknown && cached[t.InfoHash] && idc.needsLength(t.InfoHash) && idc.timeLeft() > 0
			if tv == identityRejected || (!accept(tv) && !maybe) {
				continue
			}
			r, ok := resolved[t.InfoHash]
			if !ok {
				if tried[t.InfoHash] || tries >= maxIdentityAlternatives || ctx.Err() != nil {
					continue
				}
				tries++
				tried[t.InfoHash] = true
				r = s.resolveWaiting(ctx, &probedCandidate{torrent: t}, resolve, perCandidate)
				resolved[t.InfoHash] = r
			}
			if r == nil {
				continue
			}
			tv, _, tpc := check(t, r)
			if tv != identityRejected && accept(tv) {
				return t, r, tpc
			}
		}
		return nil, nil, nil
	}

	t, r, tpc := alternative(func(v identity) bool { return v == identityConfirmed })
	if t == nil && v == identityUnknown {
		// Nothing confirmed: the unknown pick stays (as before the check).
		kept = pc
		s.dropRejectedFallback(idc, res)
		return res, nil
	}
	if t == nil {
		t, r, tpc = alternative(func(v identity) bool { return v != identityRejected })
	}
	if t == nil {
		s.logger.Warn().Int("tried", tries).Msgf("autoselect: Every release found for %s is another work (%s: %s)", media.GetTitleSafe(), pick.Name, why)
		return nil, ErrOnlyOtherWorks
	}
	kept = tpc
	var msg string
	if v == identityRejected {
		msg = fmt.Sprintf("Picked %s instead of %s, which is another show with the same name (%s)", t.Name, pick.Name, why)
	} else {
		msg = fmt.Sprintf("Picked %s instead of %s, which couldn't be checked while the results contain another show with the same name", t.Name, pick.Name)
	}
	s.logger.Info().Msg("autoselect: " + msg)
	s.log(msg)
	s.updateCandidateStatus(ctx, pick.Name, "skipped")
	s.updateCandidateStatus(ctx, t.Name, "selected")
	return r, nil
}

// dropRejectedFallback drops a #54 fallback that is another work.
func (s *AutoSelect) dropRejectedFallback(idc *identityCheck, res *Result) {
	fb := res.Fallback
	if fb == nil || fb.OriginalTorrent == nil {
		return
	}
	if v, why := idc.verdict(fb.OriginalTorrent); v == identityRejected {
		s.logger.Info().Msgf("autoselect: Dropped the fallback %s: another work (%s)", fb.OriginalTorrent.Name, why)
		res.Fallback = nil
	}
}
