package autoselect

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/util"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// perSeasonMetadata mirrors the AniZip-style data of a per-season AniList entry ("2nd Season",
// 12 episodes): every episode is in TVDB season 2, so AniDB episode 1 is S02E01.
func perSeasonMetadata() *metadata.AnimeMetadata {
	m := &metadata.AnimeMetadata{Episodes: map[string]*metadata.EpisodeMetadata{}, EpisodeCount: 12}
	for e := 1; e <= 12; e++ {
		m.Episodes[strconv.Itoa(e)] = &metadata.EpisodeMetadata{
			Episode: strconv.Itoa(e), SeasonNumber: 2, EpisodeNumber: e, AbsoluteEpisodeNumber: 12 + e,
		}
	}
	return m
}

// bleachWithoutMappingFor7 is bleachLikeMetadata where episode 7 has no season/episode (AniZip
// has such gaps, e.g. Bleach 101).
func bleachWithoutMappingFor7() *metadata.AnimeMetadata {
	m := bleachLikeMetadata()
	m.Episodes["7"] = &metadata.EpisodeMetadata{Episode: "7"}
	return m
}

// bleachWithSharedS01E07 is bleachLikeMetadata where two main episodes claim S01E07: the
// mapping of episode 7 is ambiguous.
func bleachWithSharedS01E07() *metadata.AnimeMetadata {
	m := bleachLikeMetadata()
	m.Episodes["21"] = &metadata.EpisodeMetadata{Episode: "21", SeasonNumber: 1, EpisodeNumber: 7}
	return m
}

func sxxexxName(s, e int) string {
	return fmt.Sprintf("Bleach Complete/Bleach - S%02dE%02d - Title [Bluray-1080p].mkv", s, e)
}

// TestSeasonGuardMultiFile runs the same multi-file torrents through the debrid path
// (chooseDebridFile: analyzer match, then #37's fallback rules) and the P2P path
// (chooseTorrentClientFile: analyzer match only).
func TestSeasonGuardMultiFile(t *testing.T) {
	bleach := &anilist.CompleteAnime{ID: 269}
	perSeason := &anilist.CompleteAnime{ID: 1000}
	batch := &hibiketorrent.AnimeTorrent{Name: "batch", IsBatch: true}

	completeSeries5First := append(seasonPack(5, 1, 20, sxxexxName), seasonPack(1, 1, 20, sxxexxName)...)

	tests := []struct {
		name         string
		media        *anilist.CompleteAnime
		paths        []string
		episodeCount int
		meta         *metadata.AnimeMetadata
		episode      int
		wantDebrid   int // index in paths; -1: "episode not found"
		wantP2P      int
	}{
		// The bug: S05E07 (absolute 98) was taken as episode 7.
		{
			name:       "absolute 7, pack with S05E07 then S01E07, picks S01E07",
			media:      bleach,
			paths:      []string{sxxexxName(5, 7), sxxexxName(1, 7)},
			meta:       bleachLikeMetadata(),
			episode:    7,
			wantDebrid: 1,
			wantP2P:    1,
		},
		{
			name:       "absolute 7, pack with S01E07 then S05E07, picks S01E07",
			media:      bleach,
			paths:      []string{sxxexxName(1, 7), sxxexxName(5, 7)},
			meta:       bleachLikeMetadata(),
			episode:    7,
			wantDebrid: 0,
			wantP2P:    0,
		},
		{
			name:       "absolute 7, complete series listing season 5 first, picks S01E07",
			media:      bleach,
			paths:      completeSeries5First,
			meta:       bleachLikeMetadata(),
			episode:    7,
			wantDebrid: 26,
			wantP2P:    26,
		},
		{
			name:       "absolute 7, pack with only S05E07, episode not found",
			media:      bleach,
			paths:      seasonPack(5, 1, 20, sxxexxName),
			meta:       bleachLikeMetadata(),
			episode:    7,
			wantDebrid: -1,
			wantP2P:    -1,
		},
		{
			name:  "absolute 7, Season 05 folder pack, episode not found",
			media: bleach,
			paths: seasonPack(5, 1, 20, func(s, e int) string {
				return fmt.Sprintf("Bleach/Season %02d/Bleach - %02d [1080p].mkv", s, e)
			}),
			meta:       bleachLikeMetadata(),
			episode:    7,
			wantDebrid: -1,
			wantP2P:    -1,
		},
		{
			name:       "absolute 98, S05 pack, S05E07 through #37's fallback (debrid only, as before)",
			media:      bleach,
			paths:      seasonPack(5, 1, 20, sxxexxName),
			meta:       bleachLikeMetadata(),
			episode:    98,
			wantDebrid: 6,
			wantP2P:    -1,
		},
		{
			name:  "absolute 98 inside a Season 05 folder still matches through the analyzer",
			media: bleach,
			paths: []string{
				"Bleach/Season 05/Bleach - 097 [1080p].mkv",
				"Bleach/Season 05/Bleach - 098 [1080p].mkv",
			},
			meta:       bleachLikeMetadata(),
			episode:    98,
			wantDebrid: 1,
			wantP2P:    1,
		},
		// Unchanged behaviour.
		{
			name:         "per-season entry: S02E01 is episode 1",
			media:        perSeason,
			paths:        seasonPack(2, 1, 12, sxxexxName),
			episodeCount: 12,
			meta:         perSeasonMetadata(),
			episode:      1,
			wantDebrid:   0,
			wantP2P:      0,
		},
		{
			name:  "files without a season are not guarded",
			media: bleach,
			paths: seasonPack(0, 1, 20, func(_, e int) string {
				return fmt.Sprintf("[Group] Bleach (001-020)/[Group] Bleach - %03d [1080p].mkv", e)
			}),
			meta:       bleachLikeMetadata(),
			episode:    7,
			wantDebrid: 6,
			wantP2P:    6,
		},
		{
			name:       "season-1 files are not guarded",
			media:      bleach,
			paths:      seasonPack(1, 1, 20, sxxexxName),
			meta:       bleachLikeMetadata(),
			episode:    7,
			wantDebrid: 6,
			wantP2P:    6,
		},
		{
			name:       "missing metadata keeps today's match",
			media:      bleach,
			paths:      seasonPack(5, 1, 20, sxxexxName),
			episode:    7,
			wantDebrid: 6,
			wantP2P:    6,
		},
		{
			name:       "no mapping for the requested episode keeps today's match",
			media:      bleach,
			paths:      seasonPack(5, 1, 20, sxxexxName),
			meta:       bleachWithoutMappingFor7(),
			episode:    7,
			wantDebrid: 6,
			wantP2P:    6,
		},
		{
			name:       "ambiguous mapping for the requested episode keeps today's match",
			media:      bleach,
			paths:      seasonPack(5, 1, 20, sxxexxName),
			meta:       bleachWithSharedS01E07(),
			episode:    7,
			wantDebrid: 6,
			wantP2P:    6,
		},
	}

	for _, tt := range tests {
		episodeCount := tt.episodeCount
		if episodeCount == 0 {
			episodeCount = 366
		}
		check := func(t *testing.T, want int, file interface{ GetIndex() int }, path string, err error) {
			if want < 0 {
				require.EqualError(t, err, "episode not found")
				return
			}
			require.NoError(t, err)
			require.Equal(t, want, file.GetIndex(), "selected %s", path)
			require.Equal(t, tt.paths[want], path)
		}
		t.Run("debrid/"+tt.name, func(t *testing.T) {
			s := newFallbackTestAutoSelect(tt.meta)
			file, _, err := s.chooseDebridFile(tt.media, hydrateLikeForcedMatch(tt.paths, episodeCount), tt.episode, batch)
			if err != nil {
				check(t, tt.wantDebrid, nil, "", err)
				return
			}
			check(t, tt.wantDebrid, file, file.GetPath(), nil)
		})
		t.Run("p2p/"+tt.name, func(t *testing.T) {
			s := newFallbackTestAutoSelect(tt.meta)
			file, err := s.chooseTorrentClientFile(tt.media, hydrateLikeForcedMatch(tt.paths, episodeCount), tt.episode)
			if err != nil {
				check(t, tt.wantP2P, nil, "", err)
				return
			}
			check(t, tt.wantP2P, file, file.GetPath(), nil)
		})
	}
}

// TestSeasonGuardSingleFile covers single-file torrents: the debrid path (analyzer match, then
// #37's single-video-file rule) and the P2P single-file shortcut (season guard only).
func TestSeasonGuardSingleFile(t *testing.T) {
	bleach := &anilist.CompleteAnime{ID: 269}
	perSeason := &anilist.CompleteAnime{ID: 1000}
	single := &hibiketorrent.AnimeTorrent{Name: "single"}

	tests := []struct {
		name         string
		media        *anilist.CompleteAnime
		path         string
		episodeCount int
		meta         *metadata.AnimeMetadata
		episode      int
		wantDebrid   bool
		wantP2P      bool
	}{
		{"S05E07 is not absolute 7", bleach, "Bleach - S05E07 - Title [Bluray-1080p].mkv", 0, bleachLikeMetadata(), 7, false, false},
		{"S05E07 with an absolute marker is not absolute 7", bleach, "Bleach.S05E07.Episode.98.1080p.WEB-DL.mkv", 0, bleachLikeMetadata(), 7, false, false},
		{"S05E07 is absolute 98", bleach, "Bleach.S05E07.Episode.98.1080p.WEB-DL.mkv", 0, bleachLikeMetadata(), 98, true, true},
		{"S05E08 is not absolute 98", bleach, "Bleach - S05E08 - Title [Bluray-1080p].mkv", 0, bleachLikeMetadata(), 98, false, false},
		{"S01E07 is absolute 7", bleach, "Bleach - S01E07 - Title [Bluray-1080p].mkv", 0, bleachLikeMetadata(), 7, true, true},
		{"no season: absolute 007", bleach, "[Group] Bleach - 007 [1080p].mkv", 0, bleachLikeMetadata(), 7, true, true},
		{"per-season entry: S02E01 is episode 1", perSeason, "Show S2 - S02E01 - Title [1080p].mkv", 12, perSeasonMetadata(), 1, true, true},
		{"missing metadata: S05E07 for 7 as today", bleach, "Bleach - S05E07 - Title [Bluray-1080p].mkv", 0, nil, 7, true, true},
	}

	for _, tt := range tests {
		episodeCount := tt.episodeCount
		if episodeCount == 0 {
			episodeCount = 366
		}
		t.Run("debrid/"+tt.name, func(t *testing.T) {
			s := newFallbackTestAutoSelect(tt.meta)
			file, _, err := s.chooseDebridFile(tt.media, hydrateLikeForcedMatch([]string{tt.path}, episodeCount), tt.episode, single)
			if !tt.wantDebrid {
				require.EqualError(t, err, "episode not found")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.path, file.GetPath())
		})
		t.Run("p2p/"+tt.name, func(t *testing.T) {
			s := newFallbackTestAutoSelect(tt.meta)
			require.Equal(t, !tt.wantP2P, s.singleTorrentFileRejected(tt.media, tt.path, tt.episode))
		})
	}
}

func TestNewSeasonGuard(t *testing.T) {
	require.Nil(t, newSeasonGuard(nil, 7), "no metadata")
	require.Nil(t, newSeasonGuard(perSeasonMetadata(), 1), "per-season entry: one season")
	require.Nil(t, newSeasonGuard(bleachWithoutMappingFor7(), 7), "no mapping for the episode")
	require.Nil(t, newSeasonGuard(bleachWithSharedS01E07(), 7), "ambiguous mapping")

	g := newSeasonGuard(bleachLikeMetadata(), 7)
	require.NotNil(t, g)
	require.Equal(t, seasonEpisode{season: 1, episode: 7}, g.want)
	_, reject := g.rejects(parsedFileName{season: 5, episode: 7})
	require.True(t, reject)
	_, reject = g.rejects(parsedFileName{season: 1, episode: 8})
	require.False(t, reject, "season 1 is never guarded")
	_, reject = g.rejects(parsedFileName{episode: 98})
	require.False(t, reject, "no season")
	_, reject = g.rejects(parsedFileName{season: 5, episode: 98})
	require.False(t, reject, "a position the metadata doesn't know")
}

// One INFO line per rejected file (file name, episode, expected and found season/episode), no
// links; nothing at all when the metadata is missing.
func TestSeasonGuardLogsTheRejection(t *testing.T) {
	var buf bytes.Buffer
	logger := zerolog.New(&buf).Level(zerolog.TraceLevel)
	s := New(&NewAutoSelectOptions{Logger: &logger})
	var p metadata_provider.Provider = &fakeMetadataProvider{meta: bleachLikeMetadata()}
	s.metadataProvider = util.NewRef(p)

	tor := &hibiketorrent.AnimeTorrent{
		Name:       "Bleach Complete",
		Link:       "https://tracker.example/torrent/secret-token",
		MagnetLink: "magnet:?xt=urn:btih:0000000000000000000000000000000000000000",
		IsBatch:    true,
	}
	paths := []string{sxxexxName(5, 7), sxxexxName(1, 7)}
	file, rule, err := s.chooseDebridFile(&anilist.CompleteAnime{ID: 269}, hydrateLikeForcedMatch(paths, 366), 7, tor)
	require.NoError(t, err)
	require.Empty(t, rule)
	require.Equal(t, paths[1], file.GetPath())

	var infoLines []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry), line)
		if entry["level"] == "info" {
			infoLines = append(infoLines, entry)
		}
	}
	require.Len(t, infoLines, 1)
	require.Equal(t, "Bleach - S05E07 - Title [Bluray-1080p].mkv", infoLines[0]["file"])
	require.EqualValues(t, 7, infoLines[0]["episode"])
	require.Equal(t, "S01E07", infoLines[0]["expected"])
	require.Equal(t, "S05E07", infoLines[0]["found"])
	require.NotContains(t, buf.String(), "secret-token")
	require.NotContains(t, buf.String(), "magnet:")
	require.NotContains(t, buf.String(), "Bleach Complete/", "file name only, not the path")

	// Missing metadata: today's match, and no new log line at any level.
	buf.Reset()
	var none metadata_provider.Provider = &fakeMetadataProvider{}
	s.metadataProvider = util.NewRef(none)
	file, err = s.chooseTorrentClientFile(&anilist.CompleteAnime{ID: 269}, hydrateLikeForcedMatch(paths, 366), 7)
	require.NoError(t, err)
	require.Equal(t, paths[0], file.GetPath())
	require.Empty(t, buf.String())
	require.False(t, s.singleTorrentFileRejected(&anilist.CompleteAnime{ID: 269}, paths[0], 7))
	require.Empty(t, buf.String())
}
