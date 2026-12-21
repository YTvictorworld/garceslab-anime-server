package torrent

import (
	"context"
	"fmt"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#363 review): auto-select (1080p, no previews) and the TV's release list
// (resolution "", with previews) share one cache entry for a provider that ignores the
// resolution. Auto-select writes each torrent's MagnetLink while the release list copies the
// cached torrents and fills in previews: every search must hand out its own torrents, or
// `go test -race` reports a data race.
func TestSearchResultsAreCopiesForConcurrentCallers(t *testing.T) {
	provider := &countingProvider{settings: aiostreamsLikeSettings}
	provider.set([]*hibiketorrent.AnimeTorrent{
		{Name: "[A] Example Show - 04 (1080p).mkv", InfoHash: "a4", Seeders: 9},
		{Name: "[B] Example Show - 04 (720p).mkv", InfoHash: "b4", Seeders: 3},
	}, nil)
	repo := newCountingRepo(t, provider)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() { // auto-select
			defer wg.Done()
			opts := episodeSearch(4, "1080p")
			opts.SkipPreviews = true
			data, err := repo.SearchAnime(context.Background(), opts)
			if err != nil {
				t.Error(err)
				return
			}
			for _, tr := range data.Torrents {
				tr.MagnetLink = fmt.Sprintf("magnet:?xt=urn:btih:%s", tr.InfoHash)
			}
		}()
		go func() { // the release list
			defer wg.Done()
			data, err := repo.SearchAnime(context.Background(), episodeSearch(4, ""))
			if err != nil {
				t.Error(err)
				return
			}
			for _, p := range data.Previews {
				_ = p.Torrent.MagnetLink
			}
			for _, tr := range data.Torrents {
				_ = tr.MagnetLink
			}
		}()
	}
	wg.Wait()
	// Garceslab Anime: also no second request from a search that arrives after the shared
	// call ended but before its callers filled the result cache.
	require.EqualValues(t, 1, provider.calls.Load())

	// A caller's writes never reach the cache or another caller.
	a, err := repo.SearchAnime(context.Background(), episodeSearch(4, "1080p"))
	require.NoError(t, err)
	a.Torrents[0].MagnetLink = "changed"
	b, err := repo.SearchAnime(context.Background(), episodeSearch(4, "1080p"))
	require.NoError(t, err)
	require.NotEqual(t, "changed", b.Torrents[0].MagnetLink)
	// previews point to the caller's own torrents
	for _, p := range b.Previews {
		found := false
		for _, tr := range b.Torrents {
			found = found || p.Torrent == tr
		}
		require.True(t, found, "a preview's torrent is one of the result's torrents")
	}
}
