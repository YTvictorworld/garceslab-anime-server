package anilistapi

import (
	"context"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/util"
	"seanime/internal/util/limiter"
	"seanime/internal/util/result"
	"sync"

	"github.com/samber/lo"
)

type (
	CompleteAnimeRelationTree struct {
		*result.Map[int, *anilist.CompleteAnime]
	}

	FetchMediaTreeRelation = string
)

const (
	FetchMediaTreeSequels  FetchMediaTreeRelation = "sequels"
	FetchMediaTreePrequels FetchMediaTreeRelation = "prequels"
	FetchMediaTreeAll      FetchMediaTreeRelation = "all"
)

// NewCompleteAnimeRelationTree returns a new result.Map[int, *CompleteAnime].
// It is used to store the results of FetchMediaTree or FetchMediaTree calls.
func NewCompleteAnimeRelationTree() *CompleteAnimeRelationTree {
	return &CompleteAnimeRelationTree{result.NewMap[int, *anilist.CompleteAnime]()}
}

// FetchMediaTree fetches the complete media of m and populates the tree from it (see
// FetchCompleteAnimeMediaTree). It was the method BaseAnime.FetchMediaTree.
func FetchMediaTree(m *anilist.BaseAnime, rel FetchMediaTreeRelation, anilistClient anilist.AnilistClient, rl *limiter.Limiter, tree *CompleteAnimeRelationTree, cache *CompleteAnimeCache) (err error) {
	if m == nil {
		return nil
	}

	defer util.HandlePanicInModuleWithError("anilist/BaseAnime.FetchMediaTree", &err)

	rl.Wait()
	res, err := anilistClient.CompleteAnimeByID(context.Background(), &m.ID)
	if err != nil {
		return err
	}
	return FetchCompleteAnimeMediaTree(res.GetMedia(), rel, anilistClient, rl, tree, cache)
}

// FetchCompleteAnimeMediaTree populates the CompleteAnimeRelationTree with the given media's sequels and prequels.
// It also takes a CompleteAnimeCache to store the fetched media in and avoid duplicate fetches.
// It also takes a limiter.Limiter to limit the number of requests made to the AniList API.
func FetchCompleteAnimeMediaTree(m *anilist.CompleteAnime, rel FetchMediaTreeRelation, anilistClient anilist.AnilistClient, rl *limiter.Limiter, tree *CompleteAnimeRelationTree, cache *CompleteAnimeCache) (err error) {
	if m == nil {
		return nil
	}

	defer util.HandlePanicInModuleWithError("anilist/CompleteAnime.FetchMediaTree", &err)

	if tree.Has(m.ID) {
		cache.Set(m.ID, m)
		return nil
	}
	cache.Set(m.ID, m)
	tree.Set(m.ID, m)

	if m.Relations == nil {
		return nil
	}

	// Get all edges
	edges := m.GetRelations().GetEdges()
	// Filter edges: the requested direction (Garceslab Anime, #194: "sequels" and "prequels"
	// followed both directions), released nodes with a broad format, not in the tree yet.
	edges = lo.Filter(edges, func(_edge *anilist.CompleteAnime_Relations_Edges, _ int) bool {
		return followsRelation(_edge, rel) &&
			*_edge.GetNode().Status != anilist.MediaStatusNotYetReleased &&
			_edge.IsBroadRelationFormat() && !tree.Has(_edge.GetNode().ID)
	})

	if len(edges) == 0 {
		return nil
	}

	// Garceslab Anime (#194): wait for the edges without a busy loop (it spun a CPU core
	// until the goroutines were done).
	processEdges(edges, rel, anilistClient, rl, tree, cache)
	return nil
}

// followsRelation reports whether the edge is followed for the requested relation: SEQUEL edges
// for "sequels", PREQUEL edges for "prequels", both for "all". The relation is kept for every
// level of the tree, so "all" still finds, for example, the other prequels of a sequel.
func followsRelation(edge *anilist.CompleteAnime_Relations_Edges, rel FetchMediaTreeRelation) bool {
	relationType := edge.GetRelationType()
	if relationType == nil {
		return false
	}
	switch rel {
	case FetchMediaTreeSequels:
		return *relationType == anilist.MediaRelationSequel
	case FetchMediaTreePrequels:
		return *relationType == anilist.MediaRelationPrequel
	default:
		return *relationType == anilist.MediaRelationSequel || *relationType == anilist.MediaRelationPrequel
	}
}

// processEdges fetches the next node(s) for each edge in parallel and returns when all are done.
func processEdges(edges []*anilist.CompleteAnime_Relations_Edges, rel FetchMediaTreeRelation, anilistClient anilist.AnilistClient, rl *limiter.Limiter, tree *CompleteAnimeRelationTree, cache *CompleteAnimeCache) {
	var wg sync.WaitGroup
	wg.Add(len(edges))

	for i, item := range edges {
		go func(edge *anilist.CompleteAnime_Relations_Edges, _ int) {
			defer wg.Done()
			if edge == nil {
				return
			}
			processEdge(edge, rel, anilistClient, rl, tree, cache)
		}(item, i)
	}

	wg.Wait()
}

func processEdge(edge *anilist.CompleteAnime_Relations_Edges, rel FetchMediaTreeRelation, anilistClient anilist.AnilistClient, rl *limiter.Limiter, tree *CompleteAnimeRelationTree, cache *CompleteAnimeCache) {
	defer util.HandlePanicInModuleThen("anilist/processEdge", func() {})
	cacheV, ok := cache.Get(edge.GetNode().ID)
	edgeCompleteAnime := cacheV
	if !ok {
		rl.Wait()
		// Fetch the next node
		res, err := anilistClient.CompleteAnimeByID(context.Background(), &edge.GetNode().ID)
		if err == nil {
			edgeCompleteAnime = res.GetMedia()
			cache.Set(edgeCompleteAnime.ID, edgeCompleteAnime)
		}
	}
	if edgeCompleteAnime == nil {
		return
	}
	// Fetch the next node(s), in the same direction
	err := FetchCompleteAnimeMediaTree(edgeCompleteAnime, rel, anilistClient, rl, tree, cache)
	if err != nil {
		return
	}
}
