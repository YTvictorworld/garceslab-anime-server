package catalogcache

import (
	"bytes"
	"encoding/json"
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

// freshenJSON recomputes every "timeUntilAiring" next to an "airingAt" in a cached answer (the
// airing schedules and "recently aired" lists, whose nested shapes are many). It returns data
// unchanged if it can't be read.
func freshenJSON(data []byte, now time.Time) []byte {
	if !bytes.Contains(data, []byte(`"timeUntilAiring"`)) {
		return data
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return data
	}
	freshenValue(v, now)
	out, err := json.Marshal(v)
	if err != nil {
		return data
	}
	return out
}

func freshenValue(v any, now time.Time) {
	switch t := v.(type) {
	case map[string]any:
		if at, ok := t["airingAt"].(json.Number); ok {
			if _, has := t["timeUntilAiring"]; has {
				if n, err := at.Int64(); err == nil {
					t["timeUntilAiring"] = secondsUntil(int(n), now)
				}
			}
		}
		for _, child := range t {
			freshenValue(child, now)
		}
	case []any:
		for _, child := range t {
			freshenValue(child, now)
		}
	}
}
