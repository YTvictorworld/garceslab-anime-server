package domain

import (
	"fmt"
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
	// DefaultLanguageWait is LanguageWaitLimit's default.
	DefaultLanguageWait = 3 * time.Minute
	// MaxLanguageWait is the longest LanguageWaitLimit the server accepts.
	MaxLanguageWait = 15 * time.Minute
)

// DefaultStartPolicy returns the start's default waits.
func DefaultStartPolicy() StartPolicy {
	return StartPolicy{
		AddSettle:         150 * time.Millisecond,
		FilesPoll:         2 * time.Second,
		FilesLimit:        DefaultFilesLimit,
		FilesStall:        DefaultStall,
		FilesReadFailures: 5,
		LanguageWaitLimit: DefaultLanguageWait,
		LanguageStall:     DefaultStall,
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
// far as the service tells (TorBox: its state, the done fraction, the bytes derived from it and
// the seeders; zero fields when it doesn't tell).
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
}

// Percent is Done as a whole percentage.
func (s DownloadSnapshot) Percent() int {
	return int(s.Done * 100)
}

// Moved reports whether s shows progress since prev: what counts is a change of the downloaded
// fraction or bytes, of the seeders or of the service's state (the metadata found, the download
// started). The first report counts too. Peers and speed don't: they come and go without a byte
// moving. A snapshot the service didn't report never moves.
func (s DownloadSnapshot) Moved(prev DownloadSnapshot) bool {
	if !s.Reported {
		return false
	}
	if !prev.Reported {
		return true
	}
	return s.Done != prev.Done || s.Bytes != prev.Bytes || s.Seeders != prev.Seeders || s.State != prev.State
}

// FilesWaitGivesUp decides whether the wait for the file list of a release added without it
// gives up, and says why in plain words: elapsed is the time since the wait began,
// sinceProgress the time since the download last moved (or since the wait began), last the
// service's last report. The ceiling is checked first; the stall only counts when the service
// reports the download.
func (p StartPolicy) FilesWaitGivesUp(elapsed, sinceProgress time.Duration, last DownloadSnapshot) (reason string, stalled, gaveUp bool) {
	switch {
	case elapsed >= p.FilesLimit:
		return fmt.Sprintf("the release's files were not found within %s", p.FilesLimit.Round(time.Millisecond)), false, true
	case last.Reported && p.FilesStall > 0 && sinceProgress >= p.FilesStall:
		return fmt.Sprintf("the download stopped: no progress for %s (at %d%%)", p.FilesStall.Round(time.Millisecond), last.Percent()), true, true
	}
	return "", false, false
}
