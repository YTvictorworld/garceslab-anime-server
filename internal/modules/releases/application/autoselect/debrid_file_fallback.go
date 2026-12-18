package autoselect

// Garceslab Anime: fallback rules for picking the episode file of a debrid torrent when the
// torrent analyzer finds no file for the AniDB episode.
//
// The analyzer reads "Show.S05E07..." as season 5 / episode 7 and gives it AniDB episode "7".
// For an AniList entry with absolute numbering (Bleach 1–366), episode 98 then never matches,
// although the release is that episode. See docs/features/subtitle-autoselect.md
// ("Finding the episode file").

import (
	"fmt"
	"path"
	"regexp"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	torrentanalyzer "seanime/internal/modules/releases/application/analyzer"
	"seanime/internal/util"
	"strconv"
	"strings"
)

const (
	ruleSingleVideoFile       = "single video file"
	ruleSeasonEpisodeMetadata = "season/episode from episode metadata"
	ruleAbsoluteMarker        = "explicit absolute episode in the file name"
)

// analyzedFiles is the part of a torrent analysis that chooseDebridFile needs.
type analyzedFiles interface {
	GetFiles() []*torrentanalyzer.File
}

// chooseDebridFile picks the file of the requested episode in a debrid torrent. rule is empty
// when the analyzer matched the episode, else it names the fallback rule used.
func (s *AutoSelect) chooseDebridFile(media *anilist.CompleteAnime, analysis analyzedFiles, episodeNumber int, t *hibiketorrent.AnimeTorrent) (file *torrentanalyzer.File, rule string, err error) {
	// The analyzer's match, minus files of another season (season_guard.go).
	analysisFile, found := s.findAnalyzedFile(media, analysis.GetFiles(), episodeNumber)
	if found {
		return analysisFile, "", nil
	}

	isBatch := t != nil && t.IsBatch
	file, rule, ok := pickFallbackFile(s.rules, analysis.GetFiles(), episodeNumber, isBatch, s.episodeMetadata(media))
	if !ok {
		return nil, "", fmt.Errorf("episode not found")
	}

	// One line, no links: the file name, the episode and why it was chosen.
	s.logger.Info().
		Str("file", path.Base(file.GetPath())).
		Int("episode", episodeNumber).
		Str("rule", rule).
		Msg("autoselect: Selected debrid file with a fallback rule")

	return file, rule, nil
}

// episodeMetadata returns the media's episode metadata (AniZip-style: AniDB episode → TVDB
// season/episode), or nil. The analyzer's hydrator has usually just fetched it, so it is cached.
func (s *AutoSelect) episodeMetadata(media *anilist.CompleteAnime) *metadata.AnimeMetadata {
	m, err := s.fetchEpisodeMetadata(media)
	if err != nil {
		s.logger.Debug().Err(err).Msg("autoselect: No episode metadata for the file fallback")
		return nil
	}
	return m
}

// fetchEpisodeMetadata returns the media's episode metadata without logging; nil, nil when
// there is no media or no metadata provider.
func (s *AutoSelect) fetchEpisodeMetadata(media *anilist.CompleteAnime) (*metadata.AnimeMetadata, error) {
	if media == nil || s.metadataProvider == nil || s.metadataProvider.IsAbsent() {
		return nil, nil
	}
	return s.metadataProvider.Get().GetAnimeMetadata(metadata.AnilistPlatform, media.GetID())
}

// pickFallbackFile applies the fallback rules, in order:
//
//  1. Single video file (parity with the P2P path): the torrent has exactly one video file and
//     isn't flagged as a batch, and the file's name doesn't contradict the requested episode.
//  2. Season/episode from episode metadata: the metadata maps the requested AniDB episode to one
//     season/episode, and exactly one video file is named with it.
//  3. Explicit absolute marker ("Episode.98", "- 098 -", "(98)") equal to the requested episode,
//     on exactly one video file whose season/episode doesn't contradict the metadata.
//
// Nothing is guessed: when a rule finds zero or several files, it doesn't pick one.
func pickFallbackFile(r *NameRules, files []*torrentanalyzer.File, episode int, isBatch bool, meta *metadata.AnimeMetadata) (*torrentanalyzer.File, string, bool) {
	r = r.orNew()
	// The analyzer already dropped non-video files (.nfo, -thumb.jpg, subtitles), unless the
	// torrent has no video at all; keep only real videos either way.
	videos := make([]*torrentanalyzer.File, 0, len(files))
	for _, f := range files {
		if f != nil && f.GetLocalFile() != nil && util.IsValidVideoExtension(path.Ext(f.GetPath())) {
			videos = append(videos, f)
		}
	}
	if len(videos) == 0 {
		return nil, "", false
	}

	want, haveMapping := seasonEpisodeFor(meta, episode)

	// 1. Single video file
	if len(videos) == 1 {
		if isBatch {
			// A lone file in a release flagged as a batch is a compilation or a mislabelled
			// result: not trustworthy without a match.
			return nil, "", false
		}
		n := r.parseFileName(videos[0])
		if n.contradicts(episode, want, haveMapping) {
			return nil, "", false
		}
		return videos[0], ruleSingleVideoFile, true
	}

	// 2. Season/episode from episode metadata
	if haveMapping {
		var match []*torrentanalyzer.File
		for _, f := range videos {
			n := r.parseFileName(f)
			if !n.multiEpisode && n.season == want.season && n.episode == want.episode {
				match = append(match, f)
			}
		}
		if len(match) == 1 {
			return match[0], ruleSeasonEpisodeMetadata, true
		}
		if len(match) > 1 {
			return nil, "", false
		}
	}

	// 3. Explicit absolute marker
	var match []*torrentanalyzer.File
	for _, f := range videos {
		n := r.parseFileName(f)
		if n.multiEpisode || !n.hasOnlyMarker(episode) {
			continue
		}
		if haveMapping && n.season > 0 && n.episode > 0 && (n.season != want.season || n.episode != want.episode) {
			continue
		}
		match = append(match, f)
	}
	if len(match) == 1 {
		return match[0], ruleAbsoluteMarker, true
	}

	return nil, "", false
}

type seasonEpisode struct {
	season  int
	episode int
}

// seasonEpisodeFor maps an AniDB episode to the season/episode the metadata gives it. The mapping
// is used only when it is complete and no other main episode shares the same season/episode.
func seasonEpisodeFor(meta *metadata.AnimeMetadata, episode int) (seasonEpisode, bool) {
	if meta == nil || meta.Episodes == nil {
		return seasonEpisode{}, false
	}
	key := strconv.Itoa(episode)
	ep, ok := meta.Episodes[key]
	if !ok || ep == nil || ep.SeasonNumber <= 0 || ep.EpisodeNumber <= 0 {
		return seasonEpisode{}, false
	}
	want := seasonEpisode{season: ep.SeasonNumber, episode: ep.EpisodeNumber}
	for k, other := range meta.Episodes {
		if k == key || other == nil {
			continue
		}
		if _, err := strconv.Atoi(k); err != nil {
			continue // specials ("S1"), credits, …
		}
		if other.SeasonNumber == want.season && other.EpisodeNumber == want.episode {
			return seasonEpisode{}, false
		}
	}
	return want, true
}

type parsedFileName struct {
	season       int   // 0 when not in the name or folder
	episode      int   // 0 when not parsed
	noSeasonEp   int   // the parsed episode when the name has no season, else 0
	multiEpisode bool  // "S05E07E08", "S05E01-E02", an episode range
	markers      []int // explicit absolute episode markers
}

// "Show (98)"
func parenNumberRe() *regexp.Regexp {
	return regexp.MustCompile(`\(0*(\d{1,4})\)`)
}

// "S05E07E08", "S05E01-E02", "E01-02": more than one episode in one file.
func multiEpisodeRe() *regexp.Regexp {
	return regexp.MustCompile(`(?i)\bS\d{1,2}E\d{1,4}(?:-E?|E)\d{1,4}\b`)
}

// "Episode.98", "Episode 98", "Ep98", "Ep. 98"
func episodeWordRe() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[^a-z])ep(?:isode)?[\s._-]*0*(\d{1,4})(?:v\d)?(?:[^0-9a-z]|$)`)
}

// "Show - 098 - Title", "Show - 098v2 - Title"
func dashNumberRe() *regexp.Regexp {
	return regexp.MustCompile(`\s-\s0*(\d{1,4})(?:v\d)?\s-\s`)
}

func (r *NameRules) parseFileName(f *torrentanalyzer.File) parsedFileName {
	r = r.orNew()
	lf := f.GetLocalFile()
	var n parsedFileName
	name := strings.TrimSuffix(path.Base(f.GetPath()), path.Ext(f.GetPath()))

	if lf.ParsedData != nil {
		n.season, _ = strconv.Atoi(lf.ParsedData.Season)
		n.episode, _ = strconv.Atoi(lf.ParsedData.Episode)
		n.multiEpisode = len(lf.ParsedData.EpisodeRange) > 0 || len(lf.ParsedData.SeasonRange) > 0
	}
	if r.multiEpisode.MatchString(name) {
		n.multiEpisode = true
	}
	if n.season == 0 {
		// "Bleach/Season 05/Bleach - 07.mkv": the season is in a folder name.
		for _, fd := range lf.ParsedFolderData {
			if s, err := strconv.Atoi(fd.Season); err == nil && s > 0 {
				n.season = s
			}
		}
	}
	if n.season == 0 {
		n.noSeasonEp = n.episode
	}

	year := 0
	if lf.ParsedData != nil {
		year, _ = strconv.Atoi(lf.ParsedData.Year)
	}
	add := func(v int, fromParens bool) {
		if v <= 0 {
			return
		}
		if fromParens && (v == year || (v >= 1900 && v <= 2100)) {
			return // "(2004)" is a year
		}
		// With a season, "S05 Episode 07" is the in-season number, not an absolute one.
		if n.season > 0 && v == n.episode {
			return
		}
		n.markers = append(n.markers, v)
	}
	for _, m := range r.episodeWord.FindAllStringSubmatch(name, -1) {
		v, _ := strconv.Atoi(m[1])
		add(v, false)
	}
	for _, m := range r.dashNumber.FindAllStringSubmatch(name, -1) {
		v, _ := strconv.Atoi(m[1])
		add(v, false)
	}
	for _, m := range r.parenNumber.FindAllStringSubmatch(name, -1) {
		v, _ := strconv.Atoi(m[1])
		add(v, true)
	}
	return n
}

// hasOnlyMarker reports whether the name has an absolute marker for episode and none for another.
func (n parsedFileName) hasOnlyMarker(episode int) bool {
	found := false
	for _, m := range n.markers {
		if m != episode {
			return false
		}
		found = true
	}
	return found
}

// contradicts reports whether a lone file's name says it is not the requested episode.
func (n parsedFileName) contradicts(episode int, want seasonEpisode, haveMapping bool) bool {
	if n.multiEpisode {
		return true
	}
	for _, m := range n.markers {
		if m != episode {
			return true
		}
	}
	if n.season > 0 && n.episode > 0 && haveMapping && (n.season != want.season || n.episode != want.episode) {
		return true
	}
	// "Show - 097.mkv": an episode number without a season that isn't the requested one (the
	// analyzer would have matched it if the number meant this episode).
	if n.noSeasonEp > 0 && n.noSeasonEp != episode && !n.hasOnlyMarker(episode) {
		return true
	}
	return false
}
