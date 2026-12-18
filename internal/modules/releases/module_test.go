package releases

import (
	"context"
	"github.com/gqlgo/gqlgenc/clientv2"
	"testing"

	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/util"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// The services legacy code gets through the contract (core.ConfigOptions.NewReleases) are the
// module's packages, unchanged.
func TestServices(t *testing.T) {
	logger := zerolog.Nop()
	m := New(Deps{Logger: &logger, PlatformRef: util.NewRef[platform.Platform](nil)})

	require.NotNil(t, m.NewAutoSelect(releases.AutoSelectOptions{}))
	require.Equal(t, []string{"es", "en"}, m.ParseLanguages("spa, es-419, english, Spanish"))
	pref := m.NewTrackPreference("spa", "spa, jpn, eng", "")
	require.Equal(t, releases.TrackPreference{Subtitles: []string{"es"}, Dub: []string{"es"}, IgnoredLabels: []string{"signs", "songs"}}, pref)
	require.False(t, pref.IsEmpty())

	cache := m.NewTrackProbeCache(t.TempDir())
	require.NoError(t, cache.Put("k", &releases.Tracks{DurationMs: 1440000}))
	got, ok := cache.Get("k")
	require.True(t, ok)
	require.Equal(t, int64(1440000), got.DurationMs)
	none := m.NewTrackProbeCache("")
	_, ok = none.Get("k")
	require.False(t, ok)
}

// The torrent analysis through the contract: a found file, and a missing episode as a nil
// interface (not a typed nil the caller would mistake for a file).
func TestTorrentAnalyzer(t *testing.T) {
	logger := zerolog.Nop()
	tv := anilist.MediaFormatTv
	eps := 12
	media := &anilist.CompleteAnime{ID: 7, Format: &tv, Episodes: &eps, Title: &anilist.CompleteAnime_Title{Romaji: new("Some Show")}}
	m := New(Deps{Logger: &logger, PlatformRef: util.NewRef[platform.Platform](&stubPlatform{client: &stubAnilist{media: media}})})

	analysis, err := m.TorrentAnalyzer().AnalyzeTorrentFiles(releases.AnalyzeOptions{
		Logger: &logger, Media: media, ForceMatch: true,
		Filepaths: []string{"Some Show/Some Show - 01.mkv", "Some Show/Some Show - 02.mkv"},
	})
	require.NoError(t, err)
	f, ok := analysis.GetFileByAniDBEpisode("2")
	require.True(t, ok)
	require.Equal(t, 1, f.GetIndex())
	require.Equal(t, "Some Show/Some Show - 02.mkv", f.GetPath())
	require.Equal(t, "Some Show - 02.mkv", f.GetName())

	f, ok = analysis.GetFileByAniDBEpisode("9")
	require.False(t, ok)
	require.Nil(t, f)

	// Without a platform the analysis fails, as before.
	_, err = New(Deps{Logger: &logger, PlatformRef: util.NewRef[platform.Platform](nil)}).TorrentAnalyzer().AnalyzeTorrentFiles(releases.AnalyzeOptions{Media: media})
	require.Error(t, err)
}

func TestEpisodeAvailability(t *testing.T) {
	a := NewEpisodeAvailability(func(context.Context, string, *anilist.BaseAnime, int) (bool, error) { return false, nil },
		func() (string, bool) { return "", false }, func() {})
	require.Empty(t, a.WithEpisodes(nil))
	a.Stop()
}

type stubAnilist struct {
	anilist.AnilistClient
	media *anilist.CompleteAnime
}

func (c *stubAnilist) CompleteAnimeByID(context.Context, *int, ...clientv2.RequestInterceptor) (*anilist.CompleteAnimeByID, error) {
	return &anilist.CompleteAnimeByID{Media: c.media}, nil
}

type stubPlatform struct {
	platform.Platform
	client anilist.AnilistClient
}

func (p *stubPlatform) GetAnilistClient() anilist.AnilistClient { return p.client }
