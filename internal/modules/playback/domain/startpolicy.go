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
	// FilesLimit bounds that wait (a fixed limit today; a stall cutoff would be a behaviour
	// change, plan §4.6 bis).
	FilesLimit time.Duration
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
	// DefaultLanguageWait is LanguageWaitLimit's default.
	DefaultLanguageWait = 3 * time.Minute
	// MaxLanguageWait is the longest LanguageWaitLimit the server accepts.
	MaxLanguageWait = 15 * time.Minute
)

// DefaultStartPolicy returns the waits the start has always used.
func DefaultStartPolicy() StartPolicy {
	return StartPolicy{
		AddSettle:         150 * time.Millisecond,
		FilesPoll:         2 * time.Second,
		FilesLimit:        10 * time.Minute,
		FilesReadFailures: 5,
		LanguageWaitLimit: DefaultLanguageWait,
		LanguageStall:     45 * time.Second,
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
