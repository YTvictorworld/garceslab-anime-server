package torrent_analyzer

import (
	"context"
	"sync"
	"testing"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/util"
)

// chainAnilist is an AniList client for a franchise whose entries are a sequel chain
// (1 -> 2 -> ... -> n), like a long series with many seasons and films. It counts requests.
type chainAnilist struct {
	anilist.AnilistClient
	n     int
	mu    sync.Mutex
	calls int
}

func chainMedia(id, n int) *anilist.CompleteAnime {
	tv := anilist.MediaFormatTv
	finished := anilist.MediaStatusFinished
	eps := 12
	m := &anilist.CompleteAnime{ID: id, Format: &tv, Status: &finished, Episodes: &eps,
		Title: &anilist.CompleteAnime_Title{Romaji: new("Long Franchise")}, Relations: &anilist.CompleteAnime_Relations{}}
	edge := func(to int, rel anilist.MediaRelation) {
		r := rel
		m.Relations.Edges = append(m.Relations.Edges, &anilist.CompleteAnime_Relations_Edges{
			RelationType: &r,
			Node:         &anilist.BaseAnime{ID: to, Format: &tv, Status: &finished, Title: &anilist.BaseAnime_Title{Romaji: new("Long Franchise")}},
		})
	}
	if id > 1 {
		edge(id-1, anilist.MediaRelationPrequel)
	}
	if id < n {
		edge(id+1, anilist.MediaRelationSequel)
	}
	return m
}

func (c *chainAnilist) CompleteAnimeByID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.CompleteAnimeByID, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	return &anilist.CompleteAnimeByID{Media: chainMedia(*id, c.n)}, nil
}

func (c *chainAnilist) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

type chainPlatform struct {
	platform.Platform
	client *chainAnilist
}

func (p *chainPlatform) GetAnilistClient() anilist.AnilistClient { return p.client }

// Regression test for issue #43: with ForceMatch (every auto-select analysis), the analyzer used
// to fetch the whole AniList prequel/sequel tree, one request per entry behind a 5-per-10-s
// limiter (tens of seconds for a long franchise), and then discard the matcher's result. Now it
// makes at most the hydrator's single request for the media itself, and still hydrates the
// files with the forced media.
func TestAnalyzeTorrentFiles_ForceMatchDoesNotFetchTheRelationTree(t *testing.T) {
	const franchise = 12
	client := &chainAnilist{n: franchise}
	logger := zerolog.Nop()
	media := chainMedia(6, franchise)

	a := NewAnalyzer(&NewAnalyzerOptions{
		Logger: &logger,
		Filepaths: []string{
			"Long Franchise/Long Franchise - 01.mkv",
			"Long Franchise/Long Franchise - 02.mkv",
			"Long Franchise/Long Franchise - 03.mkv",
		},
		Media:       media,
		PlatformRef: util.NewRef[platform.Platform](&chainPlatform{client: client}),
		ForceMatch:  true,
	})

	analysis, err := a.AnalyzeTorrentFiles()
	require.NoError(t, err)
	require.LessOrEqual(t, client.count(), 1, "AniList requests")

	f, ok := analysis.GetFileByAniDBEpisode("2")
	require.True(t, ok)
	require.Equal(t, 1, f.GetIndex())
	require.Equal(t, media.ID, f.GetLocalFile().MediaId)
}
