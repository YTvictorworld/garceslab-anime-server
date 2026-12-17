package anilistapi

import (
	"context"
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
	"sync"
	"testing"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCharGetStats(t *testing.T) {
	stats, err := GetStats(context.Background(), &anilist.ViewerStats{Viewer: &anilist.ViewerStats_Viewer{Statistics: &anilist.ViewerStats_Viewer_Statistics{
		Anime: &anilist.ViewerStats_Viewer_Statistics_Anime{Count: 5, MinutesWatched: 600, EpisodesWatched: 24, MeanScore: 75.5,
			Genres: []*anilist.UserGenreStats{{Genre: new("Action"), Count: 3}}},
		Manga: &anilist.ViewerStats_Viewer_Statistics_Manga{Count: 2, ChaptersRead: 40, MeanScore: 80},
	}}})
	require.NoError(t, err)
	assert.Equal(t, 5, stats.AnimeStats.Count)
	assert.Equal(t, 600, stats.AnimeStats.MinutesWatched)
	assert.Equal(t, 24, stats.AnimeStats.EpisodesWatched)
	assert.Equal(t, 75.5, stats.AnimeStats.MeanScore)
	assert.Equal(t, "Action", *stats.AnimeStats.Genres[0].Genre)
	assert.Equal(t, 40, stats.MangaStats.ChaptersRead)

	// No data: zeros, not an error.
	empty, err := GetStats(context.Background(), nil)
	require.NoError(t, err)
	assert.Equal(t, 0, empty.AnimeStats.Count)
	assert.Nil(t, empty.MangaStats.Genres)
}

func TestCharMediaResultCaches(t *testing.T) {
	b := NewBaseAnimeCache()
	b.Set(1, &anilist.BaseAnime{ID: 1})
	got, ok := b.Get(1)
	require.True(t, ok)
	assert.Equal(t, 1, got.ID)
	c := NewCompleteAnimeCache()
	c.Set(2, &anilist.CompleteAnime{ID: 2})
	_, ok = c.Get(2)
	assert.True(t, ok)
}

// mediaTreeClient answers CompleteAnimeByID from a map and counts the calls.
type mediaTreeClient struct {
	anilist.AnilistClient
	mu    sync.Mutex
	media map[int]*anilist.CompleteAnime
	calls map[int]int
}

func (c *mediaTreeClient) CompleteAnimeByID(_ context.Context, id *int, _ ...clientv2.RequestInterceptor) (*anilist.CompleteAnimeByID, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls[*id]++
	m, ok := c.media[*id]
	if !ok {
		return nil, errors.New("not found")
	}
	return &anilist.CompleteAnimeByID{Media: m}, nil
}

func treeNode(id int, edges ...*anilist.CompleteAnime_Relations_Edges) *anilist.CompleteAnime {
	return &anilist.CompleteAnime{ID: id, Status: new(anilist.MediaStatusFinished), Format: new(anilist.MediaFormatTv), Relations: &anilist.CompleteAnime_Relations{Edges: edges}}
}

func treeEdge(rel anilist.MediaRelation, id int, status anilist.MediaStatus, format anilist.MediaFormat) *anilist.CompleteAnime_Relations_Edges {
	return &anilist.CompleteAnime_Relations_Edges{RelationType: new(rel), Node: &anilist.BaseAnime{ID: id, Status: new(status), Format: new(format)}}
}

// TestCharFetchMediaTree locks how the relation tree (used by the scanner and the seasons
// row) is built: it follows SEQUEL and PREQUEL edges whose node is released and has a
// "broad" format (TV, short, ONA, OVA, movie, special), fetching each node once.
func TestCharFetchMediaTree(t *testing.T) {
	client := &mediaTreeClient{calls: map[int]int{}, media: map[int]*anilist.CompleteAnime{
		1: treeNode(1,
			treeEdge(anilist.MediaRelationSequel, 2, anilist.MediaStatusFinished, anilist.MediaFormatTv),
			treeEdge(anilist.MediaRelationPrequel, 0, anilist.MediaStatusFinished, anilist.MediaFormatOva),
			treeEdge(anilist.MediaRelationSideStory, 50, anilist.MediaStatusFinished, anilist.MediaFormatTv),    // not followed
			treeEdge(anilist.MediaRelationSequel, 51, anilist.MediaStatusNotYetReleased, anilist.MediaFormatTv), // not released
			treeEdge(anilist.MediaRelationSequel, 52, anilist.MediaStatusFinished, anilist.MediaFormatMusic),    // not a broad format
		),
		2: treeNode(2,
			treeEdge(anilist.MediaRelationPrequel, 1, anilist.MediaStatusFinished, anilist.MediaFormatTv), // already in the tree
			treeEdge(anilist.MediaRelationSequel, 3, anilist.MediaStatusReleasing, anilist.MediaFormatMovie),
		),
		3: treeNode(3),
		0: treeNode(0, treeEdge(anilist.MediaRelationPrequel, 99, anilist.MediaStatusFinished, anilist.MediaFormatTv)), // 99 fails to load
	}}

	tree := NewCompleteAnimeRelationTree()
	cache := NewCompleteAnimeCache()
	start := &anilist.BaseAnime{ID: 1}
	require.NoError(t, FetchMediaTree(start, FetchMediaTreeAll, client, newTestLimiter(), tree, cache))

	assert.ElementsMatch(t, []int{0, 1, 2, 3}, tree.Keys())
	for _, id := range []int{0, 1, 2, 3} {
		_, ok := cache.Get(id)
		assert.True(t, ok, "%d is cached", id)
		assert.Equal(t, 1, client.calls[id], "%d is fetched once", id)
	}
	assert.Equal(t, 1, client.calls[99], "a failing node is skipped")
	assert.Zero(t, client.calls[50]+client.calls[51]+client.calls[52])

	// A node already in the tree is only cached again.
	again := treeNode(1)
	require.NoError(t, FetchCompleteAnimeMediaTree(again, FetchMediaTreeAll, client, newTestLimiter(), tree, cache))
	got, _ := cache.Get(1)
	assert.Same(t, again, got)

	// nil and failing starts.
	var nilBase *anilist.BaseAnime
	assert.NoError(t, FetchMediaTree(nilBase, FetchMediaTreeAll, client, newTestLimiter(), tree, cache))
	var nilComplete *anilist.CompleteAnime
	assert.NoError(t, FetchCompleteAnimeMediaTree(nilComplete, FetchMediaTreeAll, client, newTestLimiter(), tree, cache))
	assert.EqualError(t, FetchMediaTree(&anilist.BaseAnime{ID: 404}, FetchMediaTreeAll, client, newTestLimiter(), NewCompleteAnimeRelationTree(), cache), "not found")
	assert.NoError(t, FetchCompleteAnimeMediaTree(&anilist.CompleteAnime{ID: 5}, FetchMediaTreeAll, client, newTestLimiter(), NewCompleteAnimeRelationTree(), cache), "no relations")

	// Regression test for #194: the requested direction is followed. "sequels" follows only
	// SEQUEL edges and "prequels" only PREQUEL edges, at every level; they followed both (the
	// whole family, fetching more than needed). "all" follows both at every level, as before.
	seqTree := NewCompleteAnimeRelationTree()
	require.NoError(t, FetchCompleteAnimeMediaTree(client.media[2], FetchMediaTreeSequels, client, newTestLimiter(), seqTree, NewCompleteAnimeCache()))
	assert.ElementsMatch(t, []int{2, 3}, seqTree.Keys())
	preTree := NewCompleteAnimeRelationTree()
	require.NoError(t, FetchCompleteAnimeMediaTree(client.media[2], FetchMediaTreePrequels, client, newTestLimiter(), preTree, NewCompleteAnimeCache()))
	assert.ElementsMatch(t, []int{0, 1, 2}, preTree.Keys())
	allTree := NewCompleteAnimeRelationTree()
	require.NoError(t, FetchCompleteAnimeMediaTree(client.media[2], FetchMediaTreeAll, client, newTestLimiter(), allTree, NewCompleteAnimeCache()))
	assert.ElementsMatch(t, []int{0, 1, 2, 3}, allTree.Keys())

	// "all" keeps both directions below the first level: the prequel (11) of a sequel (12)
	// that is not the starting anime is in the family too.
	branch := &mediaTreeClient{calls: map[int]int{}, media: map[int]*anilist.CompleteAnime{
		10: treeNode(10, treeEdge(anilist.MediaRelationSequel, 12, anilist.MediaStatusFinished, anilist.MediaFormatTv)),
		12: treeNode(12,
			treeEdge(anilist.MediaRelationPrequel, 10, anilist.MediaStatusFinished, anilist.MediaFormatTv),
			treeEdge(anilist.MediaRelationPrequel, 11, anilist.MediaStatusFinished, anilist.MediaFormatOva),
		),
		11: treeNode(11),
	}}
	branchTree := NewCompleteAnimeRelationTree()
	require.NoError(t, FetchCompleteAnimeMediaTree(branch.media[10], FetchMediaTreeAll, branch, newTestLimiter(), branchTree, NewCompleteAnimeCache()))
	assert.ElementsMatch(t, []int{10, 11, 12}, branchTree.Keys())
	branchTree = NewCompleteAnimeRelationTree()
	require.NoError(t, FetchCompleteAnimeMediaTree(branch.media[10], FetchMediaTreeSequels, branch, newTestLimiter(), branchTree, NewCompleteAnimeCache()))
	assert.ElementsMatch(t, []int{10, 12}, branchTree.Keys(), "only sequels: not the sequel's other prequel")
}
