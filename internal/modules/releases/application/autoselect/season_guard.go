package autoselect

// Garceslab Anime: season guard for absolutely-numbered entries.
//
// With a forced media ID, the scanner's file hydrator gives a file its parsed episode number as
// the AniDB episode whatever its season, as long as the number is within the entry's episode
// count. For an entry with absolute numbering (Bleach 1–366, where 98 is S05E07 in the episode
// metadata), "Bleach - S05E07" then becomes AniDB episode "7" and could be selected as episode 7.
// The guard rejects such files. See docs/features/subtitle-autoselect.md ("Finding the episode file").

import (
	"fmt"
	"path"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	torrentanalyzer "seanime/internal/modules/releases/application/analyzer"
	"strconv"
)

// seasonGuard knows where the requested episode and the entry's other main episodes sit in the
// metadata's seasons. A nil guard rejects nothing.
type seasonGuard struct {
	episode int
	want    seasonEpisode
	// season/episode → the main AniDB episode at that position (positions shared by two main
	// episodes are left out: ambiguous).
	positions map[seasonEpisode]int
}

// newSeasonGuard returns the guard for the requested episode, or nil (no guard, today's
// behaviour) unless:
//
//   - the metadata maps the requested episode to one season/episode, complete and unique (the
//     same condition #37's fallback uses, seasonEpisodeFor);
//   - the entry is absolutely numbered: its main episodes span two or more seasons of the
//     metadata. A per-season AniList entry ("2nd Season", 12 episodes) has all its episodes in
//     one season (S02E01–S02E12), so it never gets a guard and "S02E01" stays episode 1.
func newSeasonGuard(meta *metadata.AnimeMetadata, episode int) *seasonGuard {
	want, ok := seasonEpisodeFor(meta, episode)
	if !ok {
		return nil
	}
	positions := make(map[seasonEpisode]int, len(meta.Episodes))
	shared := make(map[seasonEpisode]bool)
	seasons := make(map[int]struct{})
	for key, ep := range meta.Episodes {
		n, err := strconv.Atoi(key)
		if err != nil || ep == nil || ep.SeasonNumber <= 0 || ep.EpisodeNumber <= 0 {
			continue // specials ("S1"), credits, episodes without a mapping
		}
		seasons[ep.SeasonNumber] = struct{}{}
		pos := seasonEpisode{season: ep.SeasonNumber, episode: ep.EpisodeNumber}
		if _, seen := positions[pos]; seen {
			shared[pos] = true
		}
		positions[pos] = n
	}
	if len(seasons) < 2 {
		return nil
	}
	for pos := range shared {
		delete(positions, pos)
	}
	return &seasonGuard{episode: episode, want: want, positions: positions}
}

// rejects reports whether a file must not be picked for the requested episode: its name or
// season folder carries an explicit season above 1 and an episode, that season/episode isn't the
// requested episode's, and the metadata places another main episode of the entry there
// ("S05E07" is episode 98, not 7). Files without a season, season-1 files and positions the
// metadata doesn't know (an absolute "098" inside a "Season 05" folder) are never rejected.
func (g *seasonGuard) rejects(n parsedFileName) (found seasonEpisode, reject bool) {
	if g == nil || n.season < 2 || n.episode <= 0 {
		return seasonEpisode{}, false
	}
	found = seasonEpisode{season: n.season, episode: n.episode}
	if found == g.want {
		return found, false
	}
	other, known := g.positions[found]
	return found, known && other != g.episode
}

func (se seasonEpisode) String() string {
	return fmt.Sprintf("S%02dE%02d", se.season, se.episode)
}

// hasLaterSeason reports whether the file's name or folder carries a season above 1. Only such
// files need the guard, so the metadata is fetched only for them.
func hasLaterSeason(n parsedFileName) bool {
	return n.season >= 2 && n.episode > 0
}

// lazySeasonGuard fetches the metadata and builds the guard on first use.
type lazySeasonGuard struct {
	s       *AutoSelect
	media   *anilist.CompleteAnime
	episode int
	built   bool
	guard   *seasonGuard
}

func (s *AutoSelect) newLazySeasonGuard(media *anilist.CompleteAnime, episode int) *lazySeasonGuard {
	return &lazySeasonGuard{s: s, media: media, episode: episode}
}

// rejectsFile applies the guard to a file and logs one INFO line when it rejects it.
func (l *lazySeasonGuard) rejectsFile(f *torrentanalyzer.File) bool {
	if f == nil || f.GetLocalFile() == nil {
		return false
	}
	n := l.s.rules.parseFileName(f)
	if !hasLaterSeason(n) {
		return false
	}
	if !l.built {
		// Quiet: missing metadata means no guard and nothing new in the logs.
		meta, _ := l.s.fetchEpisodeMetadata(l.media)
		l.guard = newSeasonGuard(meta, l.episode)
		l.built = true
	}
	found, reject := l.guard.rejects(n)
	if !reject {
		return false
	}
	// One line, no links: the file name, the requested episode and both positions.
	l.s.logger.Info().
		Str("file", path.Base(f.GetPath())).
		Int("episode", l.episode).
		Str("expected", l.guard.want.String()).
		Str("found", found.String()).
		Msg("autoselect: Rejected a file of another season for an absolutely-numbered episode")
	return true
}

// findAnalyzedFile returns the first file the analyzer gave the requested AniDB episode, like
// Analysis.GetFileByAniDBEpisode, skipping the files the season guard rejects.
func (s *AutoSelect) findAnalyzedFile(media *anilist.CompleteAnime, files []*torrentanalyzer.File, episodeNumber int) (*torrentanalyzer.File, bool) {
	key := strconv.Itoa(episodeNumber)
	guard := s.newLazySeasonGuard(media, episodeNumber)
	for _, f := range files {
		if f == nil || f.GetLocalFile() == nil || f.GetLocalFile().Metadata == nil {
			continue
		}
		if f.GetLocalFile().Metadata.AniDBEpisode != key {
			continue
		}
		if guard.rejectsFile(f) {
			continue
		}
		return f, true
	}
	return nil, false
}

// chooseTorrentClientFile picks the file of the requested episode in a multi-file torrent of the
// P2P path (no fallback rules there, as before #37).
func (s *AutoSelect) chooseTorrentClientFile(media *anilist.CompleteAnime, analysis analyzedFiles, episodeNumber int) (*torrentanalyzer.File, error) {
	f, found := s.findAnalyzedFile(media, analysis.GetFiles(), episodeNumber)
	if !found {
		return nil, fmt.Errorf("episode not found")
	}
	return f, nil
}

// singleTorrentFileRejected applies the season guard to the only file of a P2P torrent (the
// single-file shortcut, which skips the analyzer). Only the guard runs here: #37's other checks
// for debrid single files (absolute markers, numbers without a season, two-episode names) run
// after the analyzer failed to match, and without the analyzer's numbering they would reject
// files it would have accepted.
func (s *AutoSelect) singleTorrentFileRejected(media *anilist.CompleteAnime, filePath string, episodeNumber int) bool {
	files := torrentanalyzer.NewVideoFiles([]string{filePath})
	if len(files) != 1 {
		return false
	}
	return s.newLazySeasonGuard(media, episodeNumber).rejectsFile(files[0])
}
