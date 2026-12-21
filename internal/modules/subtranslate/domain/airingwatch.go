package domain

import "time"

// AiringStatus is where an airing-queue entry is (Adenda 5): an episode that has not aired
// yet, translated as soon as a release appears, so it is ready before you watch it.
type AiringStatus string

// The airing statuses.
const (
	AiringWaiting    AiringStatus = "waiting"     // not aired yet, or no usable release yet
	AiringSearching  AiringStatus = "searching"   // a check is running
	AiringQueued     AiringStatus = "queued"      // a translation job was created
	AiringDone       AiringStatus = "done"        // the job finished
	AiringHasSpanish AiringStatus = "has-spanish" // the release already has Spanish
	AiringExpired    AiringStatus = "expired"     // 7 days after airing without a release
	AiringCancelled  AiringStatus = "cancelled"
)

// Open reports whether the entry still waits for something.
func (s AiringStatus) Open() bool {
	return s == AiringWaiting || s == AiringSearching || s == AiringQueued
}

// The airing queue's limits (A5.3, A5.6).
const (
	AiringCheckEvery     = 15 * time.Minute
	AiringAfterAirDelay  = 30 * time.Minute
	AiringExpireAfter    = 7 * 24 * time.Hour
	MaxAiringPerProfile  = 10
	MaxPrefetchesPerHour = 6
)

// NextAiringCheck is when to look again (A5.3): before airing, 30 min after the airing time;
// after it, every hour for 12 h, every 2 h until 48 h, every 12 h until 7 days. expired is
// true when 7 days have passed since airing.
func NextAiringCheck(airingAt, now time.Time) (next time.Time, expired bool) {
	if now.Before(airingAt.Add(AiringAfterAirDelay)) {
		return airingAt.Add(AiringAfterAirDelay), false
	}
	since := now.Sub(airingAt)
	if since >= AiringExpireAfter {
		return now, true
	}
	step := 12 * time.Hour
	switch {
	case since < 12*time.Hour:
		step = time.Hour
	case since < 48*time.Hour:
		step = 2 * time.Hour
	}
	next = now.Add(step)
	if next.Sub(airingAt) > AiringExpireAfter {
		next = airingAt.Add(AiringExpireAfter)
	}
	return next, false
}

// InNightWindow reports whether t (in the profile's zone) is inside an optional window such
// as 02:00–08:00 (fromHour == toHour: no window, always true).
func InNightWindow(t time.Time, fromHour, toHour int) bool {
	if fromHour == toHour {
		return true
	}
	h := t.Hour()
	if fromHour < toHour {
		return h >= fromHour && h < toHour
	}
	return h >= fromHour || h < toHour
}
