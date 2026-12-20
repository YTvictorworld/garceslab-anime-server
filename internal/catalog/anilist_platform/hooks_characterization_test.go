package anilist_platform

// Characterization of the order and events of the AniList platform's plugin hooks (S-18b (d),
// #51), recorded before the hook manager was passed in instead of read from the global one.
// Golden file: testdata/hooks_characterization.golden (rewrite with UPDATE_HOOK_GOLDEN=1).

import (
	"context"
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/extensions/contracts/hook/hooktest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCharPlatformHooks(t *testing.T) {
	p := newTestPlatform(t, false)
	ctx := context.Background()
	rec := hooktest.Record(p.hooks)
	var out strings.Builder
	step := func(name string, err error) {
		t.Helper()
		require.NoError(t, err, name)
		fmt.Fprintf(&out, "== %s\n%s", name, rec.Text())
		rec.Reset()
	}

	p.client.animeCollection.MediaListCollection.Lists = []*anilist.AnimeCollection_MediaListCollection_Lists{
		animeList(new(anilist.MediaListStatusCurrent), animeEntry(21)),
		animeList(new(anilist.MediaListStatusPlanning), animeEntry(23)),
	}
	p.SetUsername("alice")

	_, err := p.GetAnimeCollection(ctx, false)
	step("GetAnimeCollection, first call", err)
	_, err = p.GetRawAnimeCollection(ctx, false)
	step("GetRawAnimeCollection, cached", err)
	_, err = p.GetAnimeCollection(ctx, false)
	step("GetAnimeCollection, cached", err)
	_, err = p.RefreshAnimeCollection(ctx)
	step("RefreshAnimeCollection", err)
	_, err = p.GetMangaCollection(ctx, false)
	step("GetMangaCollection, first call", err)
	_, err = p.RefreshMangaCollection(ctx)
	step("RefreshMangaCollection", err)
	_, err = p.GetAnime(ctx, 21)
	step("GetAnime", err)
	err = p.UpdateEntryProgress(ctx, 21, 3, new(12))
	step("UpdateEntryProgress", err)
	err = p.UpdateEntryRepeat(ctx, 21, 1)
	step("UpdateEntryRepeat", err)
	err = p.UpdateEntry(ctx, 21, new(anilist.MediaListStatusCurrent), new(80), new(4), nil, nil)
	step("UpdateEntry", err)

	hooktest.AssertGolden(t, "testdata/hooks_characterization.golden", out.String())
}
