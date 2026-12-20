package torrent

// Characterization of the order and events of the torrent search's plugin hooks (S-18b (d),
// #51), recorded before the hook manager was passed in instead of read from the global one.
// Golden file: testdata/hooks_characterization.golden (rewrite with UPDATE_HOOK_GOLDEN=1).

import (
	"context"
	"fmt"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/modules/extensions/contracts/hook/hooktest"
	"seanime/internal/testmocks"
	"seanime/internal/util"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCharTorrentSearchHooks(t *testing.T) {
	metadataCache.Clear()
	hm := hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()})
	rec := hooktest.Record(hm)
	provider := newStubAnimeProvider(hibiketorrent.AnimeProviderSettings{Type: hibiketorrent.AnimeProviderTypeMain})
	provider.searchResults = []*hibiketorrent.AnimeTorrent{
		{Name: "[Group] Hook Show - 01 (1080p).mkv", InfoHash: "hash-1", Seeders: 10},
		{Name: "[Best] Hook Show - 01-12 (1080p)", InfoHash: "hash-best", Seeders: 1, IsBestRelease: true},
	}
	repo := newTorrentRepositoryForTests(map[string]*stubAnimeProvider{"main": provider}, testmocks.NewFakeMetadataProviderBuilder().Build())
	repo.hooks = hm
	repo.SetSettings(&RepositorySettings{DefaultAnimeProvider: "main"})
	opts := AnimeSearchOptions{
		Provider: "main",
		Type:     AnimeSearchTypeSimple,
		Media:    testmocks.NewBaseAnimeBuilder(901, "Hook Show").WithEpisodes(12).Build(),
		Query:    "Hook Show",
	}

	var out strings.Builder
	_, err := repo.SearchAnime(context.Background(), opts)
	require.NoError(t, err)
	fmt.Fprintf(&out, "== SearchAnime, first search\n%s", rec.Text())
	rec.Reset()
	_, err = repo.SearchAnime(context.Background(), opts)
	require.NoError(t, err)
	fmt.Fprintf(&out, "== SearchAnime, cached\n%s", rec.Text())

	hooktest.AssertGolden(t, "testdata/hooks_characterization.golden", out.String())
}
