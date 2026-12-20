package torrent_analyzer

import (
	"strconv"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/util"
)

// seasonMetadata is a metadata provider with one entry's episodes; safe for the hydrator's
// parallel files.
type seasonMetadata struct {
	metadata_provider.Provider
	mu    sync.Mutex
	meta  *metadata.AnimeMetadata
	calls int
}

func (m *seasonMetadata) GetAnimeMetadata(metadata.Platform, int) (*metadata.AnimeMetadata, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	return m.meta, nil
}

func (m *seasonMetadata) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// absoluteMedia is an ongoing entry numbered absolutely (ONE PIECE: one AniList entry, over a
// thousand episodes, many seasons in the metadata).
func absoluteMedia() *anilist.CompleteAnime {
	m := chainMedia(21, 1)
	m.Episodes = new(1100)
	return m
}

// absoluteMetadata places episodes 1–100 in seasons: season 1 is 1–47, season 4 starts at 48
// (S04E07 is 54) and season 5 at 61, as ONE PIECE's metadata does.
func absoluteMetadata() *metadata.AnimeMetadata {
	eps := make(map[string]*metadata.EpisodeMetadata)
	for n := 1; n <= 100; n++ {
		season, ep := 1, n
		switch {
		case n >= 61:
			season, ep = 5, n-60
		case n >= 48:
			season, ep = 4, n-47
		}
		eps[strconv.Itoa(n)] = &metadata.EpisodeMetadata{Episode: strconv.Itoa(n), EpisodeNumber: ep, SeasonNumber: season, AbsoluteEpisodeNumber: n}
	}
	return &metadata.AnimeMetadata{Episodes: eps}
}

func analyzeWithMetadata(t *testing.T, media *anilist.CompleteAnime, meta *metadata.AnimeMetadata, forced bool, paths ...string) (*Analysis, *seasonMetadata) {
	t.Helper()
	provider := &seasonMetadata{meta: meta}
	logger := zerolog.Nop()
	a := NewAnalyzer(&NewAnalyzerOptions{
		Logger:              &logger,
		Filepaths:           paths,
		Media:               media,
		PlatformRef:         util.NewRef[platform.Platform](&chainPlatform{client: &chainAnilist{n: 1}}),
		MetadataProviderRef: util.NewRef[metadata_provider.Provider](provider),
		ForceMatch:          forced,
	})
	analysis, err := a.AnalyzeTorrentFiles()
	require.NoError(t, err)
	return analysis, provider
}

// Regression test for #150: a release named by season and episode ("One.Piece.S04E07...") for an
// absolutely-numbered entry got AniDB episode 7, so episode 54 was "not found in torrent". With
// the episode metadata placing S04E07 at episode 54, the file is episode 54.
func TestAnalyzeSeasonEpisodeNamesOfAnAbsolutelyNumberedEntry(t *testing.T) {
	analysis, _ := analyzeWithMetadata(t, absoluteMedia(), absoluteMetadata(), true,
		"One.Piece.S04E07.1080p.WEB.x264-Kitsune.mkv",
		"One.Piece.S04E07.1080p.WEB.x264-Kitsune.nfo",
	)
	f, ok := analysis.GetFileByAniDBEpisode("54")
	require.True(t, ok, "S04E07 is episode 54")
	require.Equal(t, 0, f.GetIndex())
	require.Equal(t, 54, f.GetLocalFile().Metadata.Episode)
	_, ok = analysis.GetFileByAniDBEpisode("7")
	require.False(t, ok, "S04E07 is not episode 7")
}

// A batch named by season and episode: every file gets its absolute episode.
func TestAnalyzeSeasonEpisodeBatchOfAnAbsolutelyNumberedEntry(t *testing.T) {
	analysis, _ := analyzeWithMetadata(t, absoluteMedia(), absoluteMetadata(), true,
		"One Piece/Season 04/One.Piece.S04E01.mkv",
		"One Piece/Season 04/One.Piece.S04E07.mkv",
		"One Piece/Season 05/One.Piece.S05E02.mkv",
		"One Piece/Season 01/One.Piece.S01E07.mkv",
	)
	for anidb, index := range map[string]int{"48": 0, "54": 1, "62": 2, "7": 3} {
		f, ok := analysis.GetFileByAniDBEpisode(anidb)
		require.True(t, ok, "episode %s", anidb)
		require.Equal(t, index, f.GetIndex(), "episode %s", anidb)
	}
}

// What doesn't change: files without a season don't read the metadata, a per-season entry keeps
// "S02E03" as episode 3, and a position the metadata doesn't know keeps the parsed number.
func TestAnalyzeSeasonEpisodeUnchangedCases(t *testing.T) {
	t.Run("absolute names", func(t *testing.T) {
		analysis, provider := analyzeWithMetadata(t, absoluteMedia(), absoluteMetadata(), true,
			"[Group] One Piece - 054 [1080p].mkv",
			"[Group] One Piece - 055 [1080p].mkv",
		)
		f, ok := analysis.GetFileByAniDBEpisode("54")
		require.True(t, ok)
		require.Equal(t, 0, f.GetIndex())
		require.Zero(t, provider.callCount(), "no season in the names: the metadata isn't read")
	})
	t.Run("per-season entry", func(t *testing.T) {
		media := chainMedia(2, 1)
		eps := map[string]*metadata.EpisodeMetadata{}
		for n := 1; n <= 12; n++ {
			eps[strconv.Itoa(n)] = &metadata.EpisodeMetadata{EpisodeNumber: n, SeasonNumber: 2, AbsoluteEpisodeNumber: 12 + n}
		}
		analysis, _ := analyzeWithMetadata(t, media, &metadata.AnimeMetadata{Episodes: eps}, true,
			"Long.Franchise.S02E03.mkv", "Long.Franchise.S02E04.mkv")
		f, ok := analysis.GetFileByAniDBEpisode("3")
		require.True(t, ok)
		require.Equal(t, 0, f.GetIndex())
	})
	t.Run("unknown position", func(t *testing.T) {
		analysis, _ := analyzeWithMetadata(t, absoluteMedia(), absoluteMetadata(), true,
			"One.Piece.S09E07.mkv", "One.Piece.S09E08.mkv")
		f, ok := analysis.GetFileByAniDBEpisode("7")
		require.True(t, ok, "as before: the parsed episode")
		require.Equal(t, 0, f.GetIndex())
	})
	t.Run("no metadata", func(t *testing.T) {
		analysis, _ := analyzeWithMetadata(t, absoluteMedia(), nil, true,
			"One.Piece.S04E07.mkv", "One.Piece.S04E08.mkv")
		_, ok := analysis.GetFileByAniDBEpisode("7")
		require.True(t, ok, "as before: the parsed episode")
	})
}
