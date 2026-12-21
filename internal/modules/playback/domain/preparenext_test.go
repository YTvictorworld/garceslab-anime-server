package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestPrepareProgressFraction(t *testing.T) {
	assert.Equal(t, 0.0, PrepareProgress{Position: 100}.Fraction(), "unknown duration")
	assert.Equal(t, 0.0, PrepareProgress{Position: -1, Duration: 100}.Fraction())
	assert.Equal(t, 0.5, PrepareProgress{Position: 50, Duration: 100}.Fraction())
	assert.Equal(t, 1.0, PrepareProgress{Position: 120, Duration: 100}.Fraction(), "capped")
}

func TestNextPrepareStep(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	at := func(pos float64) PrepareProgress {
		return PrepareProgress{MediaID: 7, Episode: 3, Position: pos, Duration: 1400}
	}
	prepared := func(mod func(*PreparedNext)) *PreparedNext {
		p := &PreparedNext{MediaID: 7, Episode: 4, At: now.Add(-10 * time.Minute), SettingsKey: "k", Found: true}
		if mod != nil {
			mod(p)
		}
		return p
	}
	cases := []struct {
		name string
		cur  *PreparedNext
		p    PrepareProgress
		key  string
		want PrepareStep
	}{
		{"before half: nothing", nil, at(600), "k", PrepareStep{}},
		{"at half: one search", nil, at(700), "k", PrepareStep{Search: true}},
		{"past the end threshold without a choice: search", nil, at(1300), "k", PrepareStep{Search: true}},
		{"unknown duration: nothing", nil, PrepareProgress{MediaID: 7, Episode: 3, Position: 900}, "k", PrepareStep{}},
		{"no media: nothing", nil, PrepareProgress{Episode: 3, Position: 900, Duration: 1000}, "k", PrepareStep{}},
		{"already searched: no second search", prepared(nil), at(800), "k", PrepareStep{}},
		{"failed search is kept: no retry", prepared(func(p *PreparedNext) { p.Found = false }), at(900), "k", PrepareStep{}},
		{"uncached at 85 %: add", prepared(nil), at(1190), "k", PrepareStep{Add: true}},
		{"already added: nothing", prepared(func(p *PreparedNext) { p.AddTried = true }), at(1300), "k", PrepareStep{}},
		{"not found at 85 %: nothing to add", prepared(func(p *PreparedNext) { p.Found = false }), at(1300), "k", PrepareStep{}},
		{"not aired: nothing", prepared(func(p *PreparedNext) { p.Found = false; p.NotAired = true }), at(1300), "k", PrepareStep{}},
		{"other anime: discard and search", prepared(func(p *PreparedNext) { p.MediaID = 8 }), at(800), "k", PrepareStep{Discard: true, Search: true}},
		{"other anime before half: discard only", prepared(func(p *PreparedNext) { p.MediaID = 8 }), at(100), "k", PrepareStep{Discard: true}},
		{"watching the prepared episode: discard", prepared(nil), PrepareProgress{MediaID: 7, Episode: 4, Position: 10, Duration: 1400}, "k", PrepareStep{Discard: true}},
		{"settings changed: discard and search again", prepared(nil), at(800), "other", PrepareStep{Discard: true, Search: true}},
		{"an hour old: discard and search again", prepared(func(p *PreparedNext) { p.At = now.Add(-time.Hour) }), at(800), "k", PrepareStep{Discard: true, Search: true}},
		{"used: nothing", prepared(func(p *PreparedNext) { p.Used = true }), at(1300), "k", PrepareStep{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, NextPrepareStep(c.cur, c.p, now, c.key))
		})
	}
}

func TestPreparedNextUsableFor(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	p := PreparedNext{MediaID: 7, Episode: 4, At: now.Add(-30 * time.Minute), SettingsKey: "k", Found: true}
	assert.True(t, p.UsableFor(7, 4, "k", now))
	assert.False(t, p.UsableFor(7, 5, "k", now), "other episode")
	assert.False(t, p.UsableFor(8, 4, "k", now), "other anime")
	assert.False(t, p.UsableFor(7, 4, "k2", now), "other settings")
	assert.False(t, p.UsableFor(7, 4, "k", now.Add(30*time.Minute)), "an hour old")
	used := p
	used.Used = true
	assert.False(t, used.UsableFor(7, 4, "k", now), "used once")
	none := p
	none.Found = false
	assert.False(t, none.UsableFor(7, 4, "k", now), "nothing found")
}

func TestShouldAddAfterSearch(t *testing.T) {
	assert.True(t, ShouldAddAfterSearch(true, 0.5), "cached: right away")
	assert.False(t, ShouldAddAfterSearch(false, 0.6), "uncached: later")
	assert.True(t, ShouldAddAfterSearch(false, 0.9), "uncached near the end: now")
}

func TestNextEpisodeOf(t *testing.T) {
	assert.Equal(t, NextEpisodeAired, NextEpisodeOf(3, 12, 0))
	assert.Equal(t, NextEpisodeAired, NextEpisodeOf(3, 0, 0), "nothing known: try")
	assert.Equal(t, NextEpisodeAired, NextEpisodeOf(3, 12, 5), "episode 4 aired, 5 is next")
	assert.Equal(t, NextEpisodeNotAired, NextEpisodeOf(3, 12, 4))
	assert.Equal(t, NextEpisodeNotAired, NextEpisodeOf(3, 0, 4), "releasing without a count")
	assert.Equal(t, NextEpisodeNone, NextEpisodeOf(12, 12, 0), "the finale")
}
