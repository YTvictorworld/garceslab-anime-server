package domain

import "testing"

// onePiece is a slice of ONE PIECE's metadata: absolute numbering over many seasons.
var onePiece = []EpisodePosition{
	{Episode: 1, Season: 1, SeasonEpisode: 1},
	{Episode: 7, Season: 1, SeasonEpisode: 7},
	{Episode: 48, Season: 4, SeasonEpisode: 1},
	{Episode: 54, Season: 4, SeasonEpisode: 7},
	{Episode: 62, Season: 5, SeasonEpisode: 2},
}

// secondSeason is a per-season AniList entry: every episode in season 2.
var secondSeason = []EpisodePosition{
	{Episode: 1, Season: 2, SeasonEpisode: 1},
	{Episode: 2, Season: 2, SeasonEpisode: 2},
	{Episode: 3, Season: 2, SeasonEpisode: 3},
}

// laterPart is the second part of a season (Part 2 continues at S04E12).
var laterPart = []EpisodePosition{
	{Episode: 1, Season: 4, SeasonEpisode: 12},
	{Episode: 2, Season: 4, SeasonEpisode: 13},
}

func TestAbsoluteEpisodeAt(t *testing.T) {
	for _, tt := range []struct {
		name            string
		positions       []EpisodePosition
		season, episode int
		want            int
		ok              bool
	}{
		{name: "S04E07 of ONE PIECE is episode 54 (#150)", positions: onePiece, season: 4, episode: 7, want: 54, ok: true},
		{name: "S05E02 of ONE PIECE is episode 62", positions: onePiece, season: 5, episode: 2, want: 62, ok: true},
		{name: "season 1 keeps its numbering", positions: onePiece, season: 1, episode: 7},
		{name: "no season", positions: onePiece, season: 0, episode: 54},
		{name: "position the metadata doesn't know", positions: onePiece, season: 9, episode: 3},
		{name: "per-season entry keeps S02E03 as episode 3", positions: secondSeason, season: 2, episode: 3},
		{name: "later part of a season is left to the part rule", positions: laterPart, season: 4, episode: 12},
		{name: "shared position is ambiguous", positions: append([]EpisodePosition{{Episode: 55, Season: 4, SeasonEpisode: 7}}, onePiece...), season: 4, episode: 7},
		{name: "positions without a mapping are ignored", positions: []EpisodePosition{{Episode: 54, Season: 4, SeasonEpisode: 7}, {Episode: 2, Season: 0, SeasonEpisode: 0}}, season: 4, episode: 7},
		{name: "no metadata", positions: nil, season: 4, episode: 7},
		{name: "episode 0", positions: onePiece, season: 4, episode: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := AbsoluteEpisodeAt(tt.positions, tt.season, tt.episode)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("AbsoluteEpisodeAt(S%02dE%02d) = %d, %v; want %d, %v", tt.season, tt.episode, got, ok, tt.want, tt.ok)
			}
		})
	}
}
