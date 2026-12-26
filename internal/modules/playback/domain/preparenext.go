package domain

// "Prepare the next episode" (Garceslab Anime, #76, plan Addendum 6): while a profile watches
// episode N, the release of N+1 is chosen once at the middle of the episode, added to the debrid
// service near the end (cached or not), and used when the profile starts
// N+1 with auto-select. These are its rules, without I/O.

import "time"

const (
	// PrepareSearchFraction: at half of episode N the release of N+1 is chosen (one search).
	PrepareSearchFraction = 0.50
	// PrepareAddFraction: an uncached choice is added to the debrid service near the end, so it
	// downloads while the profile finishes N.
	PrepareAddFraction = 0.85
	// PrepareExpiry: a choice older than this is not used (new releases may have come out).
	PrepareExpiry = time.Hour
)

// PrepareProgress is where a profile is in an episode (seconds).
type PrepareProgress struct {
	MediaID  int
	Episode  int
	Position float64
	Duration float64
}

// Fraction is how much of the episode was watched (0 when the duration is unknown).
func (p PrepareProgress) Fraction() float64 {
	if p.Duration <= 0 || p.Position <= 0 {
		return 0
	}
	f := p.Position / p.Duration
	if f > 1 {
		return 1
	}
	return f
}

// PreparedNext is a profile's preparation of an episode: what the search found and what was done
// with it. A failed or empty search is kept too (Found false), so it isn't repeated every
// progress update.
type PreparedNext struct {
	MediaID int
	// Episode is the prepared episode (N+1).
	Episode int
	At      time.Time
	// SettingsKey are the profile's release and language settings when it was chosen.
	SettingsKey string
	Found       bool
	Cached      bool
	// AddTried: it was added to the debrid service (or that failed: not retried).
	AddTried bool
	// NotAired: N+1 hasn't aired yet (nothing to choose).
	NotAired bool
	// Used: a start took it (it isn't used twice, and isn't searched again).
	Used bool
	// Skipped: the debrid service refused the add for lack of room (slots, active torrents,
	// rate limit): the preparation is dropped quietly and Next searches as usual.
	Skipped bool
}

// Expired reports whether the preparation is too old to use.
func (p PreparedNext) Expired(now time.Time) bool {
	return now.Sub(p.At) >= PrepareExpiry
}

// UsableFor reports whether a start of mediaID's episode, with these settings, may use the
// prepared release instead of searching.
func (p PreparedNext) UsableFor(mediaID, episode int, settingsKey string, now time.Time) bool {
	return p.Found && !p.Used && !p.Skipped && p.MediaID == mediaID && p.Episode == episode &&
		p.SettingsKey == settingsKey && !p.Expired(now)
}

// PrepareStep is what a progress update asks for.
type PrepareStep struct {
	// Discard the current preparation (other anime or episode, other settings, too old).
	Discard bool
	// Search the next episode's release (once per episode).
	Search bool
	// Add the prepared (uncached) release to the debrid service.
	Add bool
}

// NextPrepareStep decides what a progress update does, given the profile's current preparation
// (nil: none) and its release and language settings now.
func NextPrepareStep(cur *PreparedNext, p PrepareProgress, now time.Time, settingsKey string) PrepareStep {
	var step PrepareStep
	if p.MediaID <= 0 || p.Episode <= 0 {
		return step
	}
	if cur != nil && (cur.Expired(now) || cur.MediaID != p.MediaID || cur.Episode != p.Episode+1 || cur.SettingsKey != settingsKey) {
		step.Discard = true
		cur = nil
	}
	f := p.Fraction()
	switch {
	case cur == nil:
		step.Search = f >= PrepareSearchFraction
	case cur.Found && !cur.Used && !cur.Skipped && !cur.AddTried && f >= PrepareAddFraction:
		step.Add = true
	}
	return step
}

// ShouldAddAfterSearch reports whether a release just chosen is added to the debrid service
// now: only when the profile is already near the end of the episode (it sought past 85 %). At
// 50 % the release is only chosen; cached or not, it is added at 85 % (the owner's decision:
// the debrid account's slots and hourly limits are not spent on an episode that may not be
// watched).
func ShouldAddAfterSearch(fraction float64) bool {
	return fraction >= PrepareAddFraction
}

// NextEpisodeState is whether episode N+1 can be prepared.
type NextEpisodeState int

const (
	// NextEpisodeAired: N+1 is out (or nothing says otherwise).
	NextEpisodeAired NextEpisodeState = iota
	// NextEpisodeNotAired: N+1 is the next to air, or later.
	NextEpisodeNotAired
	// NextEpisodeNone: N was the last episode.
	NextEpisodeNone
)

// NextEpisodeOf says whether the episode after episode is out: total is the anime's episode
// count (0 or less: unknown) and nextAiring the next episode to air (0: none known).
func NextEpisodeOf(episode, total, nextAiring int) NextEpisodeState {
	next := episode + 1
	switch {
	case nextAiring > 0 && next >= nextAiring:
		return NextEpisodeNotAired
	case total > 0 && next > total:
		return NextEpisodeNone
	}
	return NextEpisodeAired
}
