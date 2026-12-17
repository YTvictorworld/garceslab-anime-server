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
	torrentanalyzer "seanime/internal/modules/releases/application/analyzer"
	"seanime/internal/util"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// fakeAnalysis stands in for a torrent analysis: the files are built exactly like the analyzer
// builds them (video files only, original indices) and hydrated like the analyzer's file
// hydrator does for a forced media ID (see hydrateLikeForcedMatch).
type fakeAnalysis struct {
	files []*torrentanalyzer.File
}

func (a *fakeAnalysis) GetFileByAniDBEpisode(episode string) (*torrentanalyzer.File, bool) {
	for _, f := range a.files {
		if f.GetLocalFile().Metadata.AniDBEpisode == episode {
			return f, true
		}
	}
	return nil, false
}

func (a *fakeAnalysis) GetFiles() []*torrentanalyzer.File {
	return a.files
}

// hydrateLikeForcedMatch sets the AniDB episode the way scanner.FileHydrator does for auto-select
// (ForceMediaId set) when the parsed episode is within the media's episode count: the parsed
// episode number, whatever the season ("Bleach.S05E07..." becomes AniDB episode "7").
func hydrateLikeForcedMatch(paths []string, episodeCount int) *fakeAnalysis {
	files := torrentanalyzer.NewVideoFiles(paths)
	for _, f := range files {
		lf := f.GetLocalFile()
		ep, err := strconv.Atoi(lf.ParsedData.Episode)
		if err == nil && ep >= 1 && ep <= episodeCount {
			lf.Metadata.AniDBEpisode = strconv.Itoa(ep)
		}
	}
	return &fakeAnalysis{files: files}
}

// fakeMetadataProvider returns fixed episode metadata (no network).
type fakeMetadataProvider struct {
	metadata_provider.Provider
	meta *metadata.AnimeMetadata
}

func (p *fakeMetadataProvider) GetAnimeMetadata(metadata.Platform, int) (*metadata.AnimeMetadata, error) {
	if p.meta == nil {
		return nil, fmt.Errorf("no metadata")
	}
	return p.meta, nil
}

// bleachLikeMetadata mirrors the AniZip-style episode data of an absolutely-numbered show
// (one entry, 1–366): AniDB episodes 92–111 are TVDB season 5, episodes 1–20, so 98 is S05E07.
func bleachLikeMetadata() *metadata.AnimeMetadata {
	m := &metadata.AnimeMetadata{Episodes: map[string]*metadata.EpisodeMetadata{}, EpisodeCount: 366}
	add := func(abs, season, ep int) {
		m.Episodes[strconv.Itoa(abs)] = &metadata.EpisodeMetadata{
			Episode: strconv.Itoa(abs), SeasonNumber: season, EpisodeNumber: ep, AbsoluteEpisodeNumber: abs,
		}
	}
	for abs := 1; abs <= 20; abs++ {
		add(abs, 1, abs)
	}
	for abs := 92; abs <= 111; abs++ {
		add(abs, 5, abs-91)
	}
	return m
}

func newFallbackTestAutoSelect(meta *metadata.AnimeMetadata) *AutoSelect {
	s := newTestAutoSelect()
	var p metadata_provider.Provider = &fakeMetadataProvider{meta: meta}
	s.metadataProvider = util.NewRef(p)
	return s
}

func seasonPack(season, from, to int, name func(s, e int) string) []string {
	var paths []string
	for e := from; e <= to; e++ {
		paths = append(paths, name(season, e))
	}
	return paths
}

func TestChooseDebridFile(t *testing.T) {
	bleach := &anilist.CompleteAnime{ID: 269}
	single := &hibiketorrent.AnimeTorrent{Name: "single"}
	batch := &hibiketorrent.AnimeTorrent{Name: "batch", IsBatch: true}

	sxxexx := func(s, e int) string {
		return fmt.Sprintf("Bleach S%02d 1080p/Bleach - S%02dE%02d - Title [Bluray-1080p].mkv", s, s, e)
	}
	sxxexxWithAbsolute := func(s, e int) string {
		return fmt.Sprintf("Bleach S%02d/Bleach.S%02dE%02d.Episode.%d.1080p.WEB-DL.mkv", s, s, e, e+91)
	}

	tests := []struct {
		name      string
		paths     []string
		torrent   *hibiketorrent.AnimeTorrent
		meta      *metadata.AnimeMetadata
		episode   int
		wantIndex int // -1: "episode not found"
		wantRule  string
	}{
		// The production failure (2026-11-30): single-file releases named by season, episode 98.
		{
			name:      "production case: single-file S05E07 named Episode.98",
			paths:     []string{"Bleach.S05E07.Episode.98.1080p.DSNP.WEB-DL.AAC2.0.H.264-ZigZag.mkv"},
			torrent:   single,
			meta:      bleachLikeMetadata(),
			episode:   98,
			wantIndex: 0,
			wantRule:  ruleSingleVideoFile,
		},
		{
			name:      "production case without episode metadata",
			paths:     []string{"Bleach.S05E07.Episode.98.1080p.DSNP.WEB-DL.AAC2.0.H.264-ZigZag.mkv"},
			torrent:   single,
			episode:   98,
			wantIndex: 0,
			wantRule:  ruleSingleVideoFile,
		},
		{
			name:      "single-file S05E07 with an episode title",
			paths:     []string{"Bleach - S05E07 - Clash! Zaraki Kenpachi vs. Ichinose Maki - [Bluray-1080p] [x265 AAC].mkv"},
			torrent:   single,
			meta:      bleachLikeMetadata(),
			episode:   98,
			wantIndex: 0,
			wantRule:  ruleSingleVideoFile,
		},
		{
			name:      "single-file S05E07 mp4 without metadata",
			paths:     []string{"Bleach - S05E07 - Clash! Zaraki Kenpachi vs. Ichinose Maki - Bluray-1080p.mp4"},
			torrent:   single,
			episode:   98,
			wantIndex: 0,
			wantRule:  ruleSingleVideoFile,
		},
		{
			name: "single video plus extras keeps the debrid index of the video",
			paths: []string{
				"Bleach S05E07/Bleach - S05E07 - Clash [Bluray-1080p].nfo",
				"Bleach S05E07/Bleach - S05E07 - Clash [Bluray-1080p]-thumb.jpg",
				"Bleach S05E07/Bleach - S05E07 - Clash [Bluray-1080p].mkv",
				"Bleach S05E07/Bleach - S05E07 - Clash [Bluray-1080p].en.srt",
				"Bleach S05E07/RARBG.txt",
			},
			torrent:   single,
			episode:   98,
			wantIndex: 2,
			wantRule:  ruleSingleVideoFile,
		},
		{
			name:      "single file of another season episode (metadata says 98 is S05E07)",
			paths:     []string{"Bleach - S05E08 - Title [Bluray-1080p].mkv"},
			torrent:   single,
			meta:      bleachLikeMetadata(),
			episode:   98,
			wantIndex: -1,
		},
		{
			name:      "single file with an absolute marker of another episode",
			paths:     []string{"Bleach.S05E08.Episode.99.1080p.WEB-DL.mkv"},
			torrent:   single,
			episode:   98,
			wantIndex: -1,
		},
		{
			name:      "single file with another absolute episode",
			paths:     []string{"[Group] Bleach - 097 [1080p].mkv"},
			torrent:   single,
			episode:   98,
			wantIndex: -1,
		},
		{
			name:      "single file holding two episodes",
			paths:     []string{"Bleach.S05E07E08.1080p.WEB-DL.mkv"},
			torrent:   single,
			episode:   98,
			wantIndex: -1,
		},
		{
			name:      "single file flagged as a batch by the provider",
			paths:     []string{"Bleach - S05E07 - Title [Bluray-1080p].mkv"},
			torrent:   batch,
			episode:   98,
			wantIndex: -1,
		},
		{
			name:      "season pack S05E01-E20 with metadata picks S05E07",
			paths:     seasonPack(5, 1, 20, sxxexx),
			torrent:   batch,
			meta:      bleachLikeMetadata(),
			episode:   98,
			wantIndex: 6,
			wantRule:  ruleSeasonEpisodeMetadata,
		},
		{
			name: "season folder pack with metadata picks Season 05/07",
			paths: seasonPack(5, 1, 20, func(s, e int) string {
				return fmt.Sprintf("Bleach/Season %02d/Bleach - %02d [1080p].mkv", s, e)
			}),
			torrent:   batch,
			meta:      bleachLikeMetadata(),
			episode:   98,
			wantIndex: 6,
			wantRule:  ruleSeasonEpisodeMetadata,
		},
		{
			name:      "season pack S05E01-E20 without metadata is not guessed",
			paths:     seasonPack(5, 1, 20, sxxexx),
			torrent:   batch,
			episode:   98,
			wantIndex: -1,
		},
		{
			name:      "season pack without metadata but with explicit absolute markers",
			paths:     seasonPack(5, 1, 20, sxxexxWithAbsolute),
			torrent:   batch,
			episode:   98,
			wantIndex: 6,
			wantRule:  ruleAbsoluteMarker,
		},
		{
			name: "season pack with two copies of S05E07 is ambiguous",
			paths: append(seasonPack(5, 1, 20, sxxexx),
				"Bleach S05 1080p/Extra/Bleach - S05E07 - Title [WEB-1080p].mkv"),
			torrent:   batch,
			meta:      bleachLikeMetadata(),
			episode:   98,
			wantIndex: -1,
		},
		{
			name:      "season pack of another season is rejected",
			paths:     seasonPack(4, 1, 20, sxxexx),
			torrent:   batch,
			meta:      bleachLikeMetadata(),
			episode:   98,
			wantIndex: -1,
		},
		{
			name: "absolute-named batch still matches through the analyzer",
			paths: seasonPack(0, 90, 110, func(_, e int) string {
				return fmt.Sprintf("[Group] Bleach (001-366)/[Group] Bleach - %03d [1080p].mkv", e)
			}),
			torrent:   batch,
			meta:      bleachLikeMetadata(),
			episode:   98,
			wantIndex: 8,
		},
		{
			name: "absolute-named batch without the episode is rejected",
			paths: seasonPack(0, 1, 50, func(_, e int) string {
				return fmt.Sprintf("[Group] Bleach (001-050)/[Group] Bleach - %03d [1080p].mkv", e)
			}),
			torrent:   batch,
			meta:      bleachLikeMetadata(),
			episode:   98,
			wantIndex: -1,
		},
		{
			name:      "normal absolute single file still matches through the analyzer",
			paths:     []string{"[Group] Bleach - 098 [1080p].mkv"},
			torrent:   single,
			episode:   98,
			wantIndex: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newFallbackTestAutoSelect(tt.meta)
			analysis := hydrateLikeForcedMatch(tt.paths, 366)

			file, rule, err := s.chooseDebridFile(bleach, analysis, tt.episode, tt.torrent)

			if tt.wantIndex < 0 {
				require.EqualError(t, err, "episode not found")
				require.Nil(t, file)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, file)
			require.Equal(t, tt.wantIndex, file.GetIndex(), "selected %s", file.GetPath())
			require.Equal(t, tt.paths[tt.wantIndex], file.GetPath())
			require.Equal(t, tt.wantRule, rule)
		})
	}
}

// The fallback logs one INFO line with the file name, the episode and the rule, never a link.
func TestChooseDebridFileLogsTheFallbackRule(t *testing.T) {
	var buf bytes.Buffer
	logger := zerolog.New(&buf)
	s := New(&NewAutoSelectOptions{Logger: &logger})
	var p metadata_provider.Provider = &fakeMetadataProvider{}
	s.metadataProvider = util.NewRef(p)

	tor := &hibiketorrent.AnimeTorrent{
		Name:       "Bleach.S05E07.Episode.98.1080p.DSNP.WEB-DL.AAC2.0.H.264-ZigZag.mkv",
		Link:       "https://tracker.example/torrent/secret-token",
		MagnetLink: "magnet:?xt=urn:btih:0000000000000000000000000000000000000000",
	}
	analysis := hydrateLikeForcedMatch([]string{"Release/" + tor.Name}, 366)

	_, rule, err := s.chooseDebridFile(&anilist.CompleteAnime{ID: 269}, analysis, 98, tor)
	require.NoError(t, err)
	require.Equal(t, ruleSingleVideoFile, rule)

	var infoLines []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry), line)
		if entry["level"] == "info" {
			infoLines = append(infoLines, entry)
		}
	}
	require.Len(t, infoLines, 1)
	require.Equal(t, tor.Name, infoLines[0]["file"])
	require.EqualValues(t, 98, infoLines[0]["episode"])
	require.Equal(t, ruleSingleVideoFile, infoLines[0]["rule"])
	require.NotContains(t, buf.String(), "secret-token")
	require.NotContains(t, buf.String(), "magnet:")

	// No fallback, no INFO line.
	buf.Reset()
	_, rule, err = s.chooseDebridFile(&anilist.CompleteAnime{ID: 269}, hydrateLikeForcedMatch([]string{"[Group] Bleach - 098 [1080p].mkv"}, 366), 98, tor)
	require.NoError(t, err)
	require.Empty(t, rule)
	require.NotContains(t, buf.String(), `"level":"info"`)
}
