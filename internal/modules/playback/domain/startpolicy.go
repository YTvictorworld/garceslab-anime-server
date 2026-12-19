package domain

import (
	"fmt"
	"strings"
	"time"
)

// StartPolicy holds the waits of a stream start (plan §4.6 bis: the times are policy, not numbers
// hidden in the code). DefaultStartPolicy has today's values; the application overrides some
// (an environment variable, tests).
type StartPolicy struct {
	// AddSettle is the pause after adding the release, before asking for its link.
	AddSettle time.Duration
	// FilesPoll is how often the account's file list of a release added without one is read.
	FilesPoll time.Duration
	// FilesLimit is that wait's absolute ceiling, only a safety net: the wait gives up much
	// sooner when the download stops progressing (FilesStall). Plan §4.6 bis: a slow download
	// that keeps moving isn't cut, a stuck one doesn't wait for the ceiling.
	FilesLimit time.Duration
	// FilesStall is how long the download of a release added without its file list may make no
	// progress (DownloadSnapshot.Moved) before the wait gives up. Not counted when the service
	// reports nothing about the download: then only FilesLimit applies.
	FilesStall time.Duration
	// FilesSlowPhaseStall replaces FilesStall while the service is in a phase where nothing
	// visibly moves for a while although the release is fine: fetching the torrent's metadata
	// (TorBox's "metaDL", with no seeder yet) or processing the finished download (100 %, the
	// file list still empty). Still bounded, so a dead torrent doesn't wait for the ceiling.
	FilesSlowPhaseStall time.Duration
	// FilesNoDataLimit bounds how long the wait goes on while only weak signs come (peers or
	// seeders coming and going, a moment of speed) and no byte, fraction or state moves: a dead
	// torrent whose peer count oscillates mustn't wait for the ceiling.
	FilesNoDataLimit time.Duration
	// FilesReadFailures is how many reads in a row may fail before the wait gives up.
	FilesReadFailures int
	// LanguageWaitLimit bounds the wait for an uncached release in the profile's subtitle
	// language (#54) before another release starts.
	LanguageWaitLimit time.Duration
	// LanguageStall is how long that release's download may make no progress before the wait
	// gives up.
	LanguageStall time.Duration
}

const (
	// DefaultFilesLimit is FilesLimit's default: high, so a slow download that keeps moving
	// (an hour for a big pack) isn't cut; before the stall cutoff it was a fixed 10 min.
	DefaultFilesLimit = 2 * time.Hour
	// DefaultStall is FilesStall's and LanguageStall's default.
	DefaultStall = 45 * time.Second
	// DefaultSlowPhaseStall is FilesSlowPhaseStall's default.
	DefaultSlowPhaseStall = 5 * time.Minute
	// DefaultNoDataLimit is FilesNoDataLimit's default.
	DefaultNoDataLimit = 10 * time.Minute
	// DefaultLanguageWait is LanguageWaitLimit's default.
	DefaultLanguageWait = 3 * time.Minute
	// MaxLanguageWait is the longest LanguageWaitLimit the server accepts.
	MaxLanguageWait = 15 * time.Minute
)

// DefaultStartPolicy returns the start's default waits.
func DefaultStartPolicy() StartPolicy {
	return StartPolicy{
		AddSettle:           150 * time.Millisecond,
		FilesPoll:           2 * time.Second,
		FilesLimit:          DefaultFilesLimit,
		FilesStall:          DefaultStall,
		FilesSlowPhaseStall: DefaultSlowPhaseStall,
		FilesNoDataLimit:    DefaultNoDataLimit,
		FilesReadFailures:   5,
		LanguageWaitLimit:   DefaultLanguageWait,
		LanguageStall:       DefaultStall,
	}
}

// LanguageWaitCheck is how often a language wait checks its limit and stall: a quarter of the
// shorter of the two, at most a second, at least 10 ms.
func (p StartPolicy) LanguageWaitCheck() time.Duration {
	return max(min(p.LanguageStall/4, p.LanguageWaitLimit/4, time.Second), 10*time.Millisecond)
}

// LanguageWaitGivesUp decides whether a language wait gives up, and says why: elapsed is the time
// since the wait began, sinceProgress the time since the download progress last changed (the
// stall isn't counted while stallPaused: the service is fetching the release's metadata),
// percent the last progress (-1: none yet). The limit is checked first.
func (p StartPolicy) LanguageWaitGivesUp(elapsed, sinceProgress time.Duration, stallPaused bool, percent int) (reason string, gaveUp bool) {
	switch {
	case elapsed >= p.LanguageWaitLimit:
		return fmt.Sprintf("not ready after %s", p.LanguageWaitLimit.Round(time.Millisecond)), true
	case !stallPaused && sinceProgress >= p.LanguageStall:
		return fmt.Sprintf("no download progress for %s (at %d%%)", p.LanguageStall.Round(time.Millisecond), max(percent, 0)), true
	}
	return "", false
}

// DownloadSnapshot is one report of the debrid service about a release it is downloading, as
// far as the service tells (TorBox: its state, the done fraction with about seven significant
// digits, the bytes derived from it, the speed, the seeders and the peers; zero fields when it
// doesn't tell).
type DownloadSnapshot struct {
	// Reported: the service told something about the download. When it never does, the stall
	// can't be measured and only the wait's ceiling applies.
	Reported bool
	// State is the service's own word for the download ("metaDL", "downloading", "stalled (no
	// seeds)"), only compared.
	State string
	// Done is the downloaded fraction, 0 to 1.
	Done float64
	// Bytes is how much is downloaded.
	Bytes int64
	// Seeders is how many seeders the service sees.
	Seeders int
	// Peers is how many peers the service is connected to.
	Peers int
	// Speed is the download speed in bytes per second.
	Speed int64
}

// Percent is Done as a whole percentage.
func (s DownloadSnapshot) Percent() int {
	return int(s.Done * 100)
}

// Advanced reports whether s shows real progress since prev: a change of the downloaded
// fraction or bytes, or of the service's state (the metadata found, the download started). The
// first report counts too. A snapshot the service didn't report never advances.
func (s DownloadSnapshot) Advanced(prev DownloadSnapshot) bool {
	if !s.Reported {
		return false
	}
	if !prev.Reported {
		return true
	}
	return s.Done != prev.Done || s.Bytes != prev.Bytes || s.State != prev.State
}

// Moved reports whether s shows any sign of life since prev: real progress (Advanced), or a weak
// sign: a download speed above zero (bytes may be coming while the service refreshes or rounds
// the fraction slowly), or a change of the seeders or peers. Peers that stay connected without
// sending anything don't count: a real TorBox torrent sat "incomplete" at 0.6 % with 2 peers
// and speed 0. Weak signs alone only keep the wait going for StartPolicy.FilesNoDataLimit.
func (s DownloadSnapshot) Moved(prev DownloadSnapshot) bool {
	if s.Advanced(prev) {
		return true
	}
	if !s.Reported {
		return false
	}
	return s.Speed > 0 || s.Seeders != prev.Seeders || s.Peers != prev.Peers
}

// SlowPhase reports whether the service is in a phase where nothing visibly moves for a while
// although the release is fine: fetching the torrent's metadata (a state with "meta", TorBox's
// "metaDL") or processing the finished download (100 %, or a "processing" state, while the file
// list is still empty).
func (s DownloadSnapshot) SlowPhase() bool {
	state := strings.ToLower(s.State)
	return strings.Contains(state, "meta") || strings.Contains(state, "process") || s.Done >= 1
}

// FilesWaitGivesUp decides whether the wait for the file list of a release added without it
// gives up, and says why in plain words: elapsed is the time since the wait began,
// sinceProgress the time since the download last showed any sign of life (Moved),
// sinceAdvance the time since it last really progressed (Advanced; both from the wait's start
// when nothing came), last the service's last report. The ceiling is checked first; the stall
// and the no-data limit only count when the service reports the download.
func (p StartPolicy) FilesWaitGivesUp(elapsed, sinceProgress, sinceAdvance time.Duration, last DownloadSnapshot) (reason string, stalled, gaveUp bool) {
	switch {
	case elapsed >= p.FilesLimit:
		return fmt.Sprintf("the release's files were not found within %s", p.FilesLimit.Round(time.Millisecond)), false, true
	}
	stall := p.FilesStall
	if last.SlowPhase() && p.FilesSlowPhaseStall > stall {
		stall = p.FilesSlowPhaseStall
	}
	if last.Reported && stall > 0 && sinceProgress >= stall {
		return fmt.Sprintf("the download stopped: no progress for %s (at %d%%)", stall.Round(time.Millisecond), last.Percent()), true, true
	}
	if last.Reported && p.FilesNoDataLimit > 0 && sinceAdvance >= p.FilesNoDataLimit {
		return fmt.Sprintf("the download stopped: nothing downloaded for %s (at %d%%)", p.FilesNoDataLimit.Round(time.Millisecond), last.Percent()), true, true
	}
	return "", false, false
}
