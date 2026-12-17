package anilistapi

import (
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/util/result"
)

type BaseAnimeCache struct {
	*result.Cache[int, *anilist.BaseAnime]
}

// NewBaseAnimeCache returns a new result.Cache[int, *BaseAnime].
// It is used to temporarily store the results of FetchMediaTree calls.
func NewBaseAnimeCache() *BaseAnimeCache {
	return &BaseAnimeCache{result.NewCache[int, *anilist.BaseAnime]()}
}

type CompleteAnimeCache struct {
	*result.Cache[int, *anilist.CompleteAnime]
}

// NewCompleteAnimeCache returns a new result.Cache[int, *CompleteAnime].
// It is used to temporarily store the results of FetchMediaTree calls.
func NewCompleteAnimeCache() *CompleteAnimeCache {
	return &CompleteAnimeCache{result.NewCache[int, *anilist.CompleteAnime]()}
}
