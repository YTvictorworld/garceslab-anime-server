package matching

// NormalizedMediaFromAnilistComplete was in the scanner's media_fetcher.go; the torrent analysis
// uses it to build the matcher's media (refactor step S-14).

import (
	"seanime/internal/catalog/anime"
	"seanime/internal/modules/catalog/contracts/anilist"
)

func NormalizedMediaFromAnilistComplete(c []*anilist.CompleteAnime) []*anime.NormalizedMedia {
	normalizedMediaMap := make(map[int]*anime.NormalizedMedia)

	// Convert CompleteAnime to NormalizedMedia and flatten relations
	for _, m := range c {
		if _, found := normalizedMediaMap[m.ID]; !found {
			normalizedMediaMap[m.ID] = anime.NewNormalizedMedia(m.ToBaseAnime())
		}

		// Process relations
		if m.Relations != nil && m.Relations.Edges != nil && len(m.Relations.Edges) > 0 {
			for _, edgeM := range m.Relations.Edges {
				if edgeM.Node == nil || edgeM.Node.Format == nil || edgeM.RelationType == nil {
					continue
				}
				if *edgeM.Node.Format != anilist.MediaFormatMovie &&
					*edgeM.Node.Format != anilist.MediaFormatOva &&
					*edgeM.Node.Format != anilist.MediaFormatSpecial &&
					*edgeM.Node.Format != anilist.MediaFormatTv {
					continue
				}
				if *edgeM.RelationType != anilist.MediaRelationPrequel &&
					*edgeM.RelationType != anilist.MediaRelationSequel &&
					*edgeM.RelationType != anilist.MediaRelationSpinOff &&
					*edgeM.RelationType != anilist.MediaRelationAlternative &&
					*edgeM.RelationType != anilist.MediaRelationParent {
					continue
				}
				// Make sure we don't overwrite the original media in the map
				if _, found := normalizedMediaMap[edgeM.Node.ID]; !found {
					normalizedMediaMap[edgeM.Node.ID] = anime.NewNormalizedMedia(edgeM.Node)
				}
			}
		}
	}

	ret := make([]*anime.NormalizedMedia, 0, len(normalizedMediaMap))

	for _, m := range normalizedMediaMap {
		ret = append(ret, m)
	}

	return ret
}
