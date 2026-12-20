// Package domain holds the releases module's rules that need no I/O.
package domain

// EpisodePosition is where the episode metadata (AniZip-style: AniDB episode → TVDB
// season/episode) places one main episode of an AniList entry.
type EpisodePosition struct {
	Episode       int // the AniDB episode ("54")
	Season        int // its season in the metadata (4)
	SeasonEpisode int // its episode within that season (7)
}

// AbsoluteEpisodeAt maps a file named by season and episode ("S04E07") to the AniDB episode
// that sits there in an absolutely-numbered entry (ONE PIECE 54, #150). It answers false, and
// the file keeps its usual numbering, unless all of these hold:
//
//   - the season is 2 or more and the episode 1 or more (season 1 is numbered the same both ways);
//   - the entry is absolutely numbered: its main episodes span two or more seasons. A per-season
//     entry ("2nd Season", S02E01–S02E12) or a later part of a season (S04E12–S04E22) has all its
//     episodes in one season, so "S02E03" there stays episode 3;
//   - exactly one main episode sits at that season/episode (a shared position is ambiguous).
func AbsoluteEpisodeAt(positions []EpisodePosition, season, episode int) (int, bool) {
	if season < 2 || episode < 1 {
		return 0, false
	}
	seasons := make(map[int]struct{})
	found, matches := 0, 0
	for _, p := range positions {
		if p.Episode < 1 || p.Season < 1 || p.SeasonEpisode < 1 {
			continue // no mapping
		}
		seasons[p.Season] = struct{}{}
		if p.Season == season && p.SeasonEpisode == episode {
			found = p.Episode
			matches++
		}
	}
	if len(seasons) < 2 || matches != 1 {
		return 0, false
	}
	return found, true
}
