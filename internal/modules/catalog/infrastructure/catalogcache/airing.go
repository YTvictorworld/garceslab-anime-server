package catalogcache

import (
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
	"time"
)

// errEmptyAnswer: AniList answered nothing and no error; nothing is cached.
var errEmptyAnswer = errors.New("catalog cache: empty answer from AniList")

// untilAired shortens the expiry of an airing anime: it expires Policy.AiringMargin after its
// next episode airs (airingAt, Unix seconds; 0: not airing), so the new episode shows up soon.
func (cl *Client) untilAired(airingAt int, ttlEnd time.Time) time.Time {
	if airingAt <= 0 {
		return ttlEnd
	}
	aired := time.Unix(int64(airingAt), 0).Add(cl.cache.policy.AiringMargin)
	if aired.Before(ttlEnd) {
		// An episode that should have aired already (AniList late): the earliest of the two
		// still holds at least a minute, so a late answer isn't asked again on every read.
		return maxTime(aired, cl.cache.now().Add(time.Minute))
	}
	return ttlEnd
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func baseAiringAt(m *anilist.BaseAnime) int {
	if m == nil || m.NextAiringEpisode == nil {
		return 0
	}
	return m.NextAiringEpisode.AiringAt
}

func completeAiringAt(m *anilist.CompleteAnime) int {
	if m == nil || m.NextAiringEpisode == nil {
		return 0
	}
	return m.NextAiringEpisode.AiringAt
}

// secondsUntil is AniList's timeUntilAiring computed now (never negative).
func secondsUntil(airingAt int, now time.Time) int {
	return max(0, airingAt-int(now.Unix()))
}

// freshenBase recomputes the "seconds until the next episode" of a cached answer: AniList
// computes it when it answers, so a cached copy would count from the time it was fetched.
func freshenBase(m *anilist.BaseAnime, now time.Time) {
	if m != nil && m.NextAiringEpisode != nil {
		m.NextAiringEpisode.TimeUntilAiring = secondsUntil(m.NextAiringEpisode.AiringAt, now)
	}
}

func freshenComplete(m *anilist.CompleteAnime, now time.Time) {
	if m != nil && m.NextAiringEpisode != nil {
		m.NextAiringEpisode.TimeUntilAiring = secondsUntil(m.NextAiringEpisode.AiringAt, now)
	}
}

func freshenBaseList(list []*anilist.BaseAnime, now time.Time) {
	for _, m := range list {
		freshenBase(m, now)
	}
}
