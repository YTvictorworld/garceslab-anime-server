package debridstream

import (
	"strconv"
	"sync"
	"testing"

	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/metadata"
	"seanime/internal/modules/catalog/contracts/platform"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	releasesmodule "seanime/internal/modules/releases"
	"seanime/internal/testmocks"
	"seanime/internal/util"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// lockedMetadata serves one entry's episode metadata to the analyzer's parallel files.
type lockedMetadata struct {
	metadata_provider.Provider
	mu   sync.Mutex
	meta *metadata.AnimeMetadata
}

func (m *lockedMetadata) GetAnimeMetadata(metadata.Platform, int) (*metadata.AnimeMetadata, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.meta, nil
}

// onePieceMetadata places episodes 1–100 as ONE PIECE's metadata does around #150's case:
// season 4 starts at episode 48, so S04E07 is episode 54.
func onePieceMetadata() *metadata.AnimeMetadata {
	eps := make(map[string]*metadata.EpisodeMetadata)
	for n := 1; n <= 100; n++ {
		season, ep := 1, n
		switch {
		case n >= 61:
			season, ep = 5, n-60
		case n >= 48:
			season, ep = 4, n-47
		}
		eps[strconv.Itoa(n)] = &metadata.EpisodeMetadata{EpisodeNumber: ep, SeasonNumber: season, AbsoluteEpisodeNumber: n}
	}
	return &metadata.AnimeMetadata{Episodes: eps}
}

func seasonFileRepo(meta *metadata.AnimeMetadata) *Repository {
	logger := zerolog.Nop()
	return &Repository{
		logger: &logger,
		releases: releasesmodule.New(releasesmodule.Deps{
			Logger:              &logger,
			MetadataProviderRef: util.NewRef[metadata_provider.Provider](&lockedMetadata{meta: meta}),
			PlatformRef:         util.NewRef[platform.Platform](testmocks.NewFakePlatformBuilder().Build()),
		}),
	}
}

func onePieceMedia() *anilist.CompleteAnime {
	tv := anilist.MediaFormatTv
	releasing := anilist.MediaStatusReleasing
	return &anilist.CompleteAnime{ID: 21, Format: &tv, Status: &releasing, Episodes: new(1100),
		Title: &anilist.CompleteAnime_Title{Romaji: new("ONE PIECE"), English: new("ONE PIECE")}}
}

// kitsuneRelease is #150's single-episode release, with its .nfo next to the video.
func kitsuneRelease() *debrid.TorrentInfo {
	return &debrid.TorrentInfo{Name: "One.Piece.S04E07.1080p.WEB.x264-Kitsune", Files: []*debrid.TorrentItemFile{
		{ID: "a", Name: "One.Piece.S04E07.1080p.WEB.x264-Kitsune.mkv", Path: "/One.Piece.S04E07.1080p.WEB.x264-Kitsune/One.Piece.S04E07.1080p.WEB.x264-Kitsune.mkv"},
		{ID: "b", Name: "One.Piece.S04E07.1080p.WEB.x264-Kitsune.nfo", Path: "/One.Piece.S04E07.1080p.WEB.x264-Kitsune/One.Piece.S04E07.1080p.WEB.x264-Kitsune.nfo"},
	}}
}

// Regression test for #150: picking a release named by season and episode (S04E07) for an
// absolutely-numbered anime (ONE PIECE episode 54) failed with "could not find episode 54 in
// torrent". The episode metadata places S04E07 at episode 54, so its file is chosen.
func TestChooseManualFileSeasonEpisodeOfAbsolutelyNumberedAnime(t *testing.T) {
	r := seasonFileRepo(onePieceMetadata())
	got, err := r.chooseManualFile(kitsuneRelease(), &hibiketorrent.AnimeTorrent{Name: "One.Piece.S04E07.1080p.WEB.x264-Kitsune"}, onePieceMedia(), 54, nil)
	require.NoError(t, err)
	require.Equal(t, "a", got.fileId)
}

// When the metadata can't place the file (no metadata here), the error says why instead of a
// bare "could not find episode".
func TestChooseManualFileSeasonEpisodeWithoutMapping(t *testing.T) {
	r := seasonFileRepo(nil)
	_, err := r.chooseManualFile(kitsuneRelease(), &hibiketorrent.AnimeTorrent{Name: "One.Piece.S04E07.1080p.WEB.x264-Kitsune"}, onePieceMedia(), 54, nil)
	require.EqualError(t, err, "could not find episode 54 in torrent: its files are numbered by season and episode (S04E07), and the episode list doesn't say which of them is episode 54; choose another release")
}

func TestEpisodeNotFoundError(t *testing.T) {
	for _, tt := range []struct {
		name  string
		paths []string
		want  string
	}{
		{"absolute names", []string{"/Show/Show - 053.mkv"}, "could not find episode 54 in torrent"},
		{"season 1 names", []string{"/Show/Show.S01E07.mkv"}, "could not find episode 54 in torrent"},
		{"season name on a non-video file", []string{"/Show/Show.S04E07.nfo", "/Show/Show - 053.mkv"}, "could not find episode 54 in torrent"},
		{"season names", []string{"/Show/Show.S04E08.mkv"}, "could not find episode 54 in torrent: its files are numbered by season and episode (S04E08), and the episode list doesn't say which of them is episode 54; choose another release"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.EqualError(t, episodeNotFoundError(54, tt.paths), tt.want)
		})
	}
}
