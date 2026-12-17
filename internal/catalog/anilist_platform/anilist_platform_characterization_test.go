package anilist_platform

import (
	"context"
	"errors"
	"seanime/internal/catalog/anilistcache"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/catalog/infrastructure/catalogcache"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/samber/mo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCharPlatformConstruction locks how the platform is built and closed.
func TestCharPlatformConstruction(t *testing.T) {
	p := newTestPlatform(t, true)

	// The AniList client is wrapped in a cache layer, behind the catalog cache (two-level catalog
	// cache, PLAN §8.8; it was the layer itself, network first); GetAnilistClient returns the
	// catalog cache's client.
	_, isCatalogCache := p.GetAnilistClient().(*catalogcache.Client)
	assert.True(t, isCatalogCache)
	_, hasCacheLayer := anilistcache.Layer(p.GetAnilistClient())
	assert.True(t, hasCacheLayer)
	assert.NotNil(t, p.GetCustomSourceManager())

	// The collection reads below go through the cache layer, as in the app (#181 is fixed).

	// No user name yet: collections are not fetched (nil, no error, no request).
	coll, err := p.GetAnimeCollection(context.Background(), false)
	assert.NoError(t, err)
	assert.Nil(t, coll)
	assert.Zero(t, p.client.count("AnimeCollection"))

	// SetUsername("") still counts as "set": requests are made with an empty name.
	p.SetUsername("")
	_, err = p.GetAnimeCollection(context.Background(), false)
	require.NoError(t, err)
	require.Len(t, p.client.userNames, 1)
	assert.Equal(t, "", *p.client.userNames[0])

	// The fixture client of the tests counts as having a user (nil name).
	fixture := &AnilistPlatform{useFixtureCollections: true}
	name, ok := fixture.getUsername()
	assert.True(t, ok)
	assert.Nil(t, name)
	_, ok = (&AnilistPlatform{}).getUsername()
	assert.False(t, ok)
}

// TestSetAnilistClientClosesTheReplacedCacheLayer is the regression test for #191 (a #148
// leftover): SetAnilistClient swapped the client without closing the cache layer it replaced,
// and Close then closed only the new client, so the old layer's background work kept running.
func TestSetAnilistClientClosesTheReplacedCacheLayer(t *testing.T) {
	p := newTestPlatform(t, true)
	old, ok := anilistcache.Layer(p.anilistClient) // behind the catalog cache's client
	require.True(t, ok)
	t.Cleanup(old.Close)

	// The same client again: kept as it is.
	p.SetAnilistClient(old)
	assert.Same(t, old, p.anilistClient)

	p.SetAnilistClient(newPlatClient(t))

	// A media read on a working cache layer schedules the "which media are in the collection"
	// refresh in the background, which asks the fake for the collections within milliseconds.
	// On the closed (replaced) layer no background work starts. (Before the fix the call came
	// in a few milliseconds; a negative check can only wait a while.)
	before := p.client.count("AnimeCollection")
	_, err := old.BaseAnimeByID(context.Background(), new(21))
	require.NoError(t, err)
	require.Never(t, func() bool { return p.client.count("AnimeCollection") > before }, 500*time.Millisecond, 5*time.Millisecond,
		"the replaced cache layer was not closed: it still runs background work")
}

// TestCharGetAnime locks single-anime reads: AniList or a custom source, an in-memory cache
// (30 min, 50 items) and the "get anime" hook, which runs on every read, cached or not.
func TestCharGetAnime(t *testing.T) {
	p := newTestPlatform(t, false)
	ctx := context.Background()
	hookRuns := 0
	p.hooks.OnGetAnime().BindFunc(func(e hook_resolver.Resolver) error {
		hookRuns++
		return e.Next()
	})

	a, err := p.GetAnime(ctx, 21)
	require.NoError(t, err)
	assert.Equal(t, "AniList", *a.Title.English)
	_, err = p.GetAnime(ctx, 21)
	require.NoError(t, err)
	assert.Equal(t, 1, p.client.count("BaseAnimeByID"), "the second read is cached")
	assert.Equal(t, 2, hookRuns)

	p.ClearCache()
	_, err = p.GetAnime(ctx, 21)
	require.NoError(t, err)
	assert.Equal(t, 2, p.client.count("BaseAnimeByID"), "ClearCache empties it")

	// A custom source id goes to the extension; the media gets the custom id and site URL.
	c, err := p.GetAnime(ctx, customID(7))
	require.NoError(t, err)
	assert.Equal(t, customID(7), c.ID)
	assert.Equal(t, "ext_custom_source_"+fakeExtID, *c.SiteURL)
	assert.Equal(t, "Custom Anime", *c.Title.UserPreferred, "the English title becomes the preferred one")
	assert.Equal(t, 2, p.client.count("BaseAnimeByID"))

	_, err = p.GetAnime(ctx, customID(99))
	assert.EqualError(t, err, "no anime found")
	_, err = p.GetAnime(ctx, customIDFor(9, 7))
	assert.EqualError(t, err, "custom source does not exist or identifier has changed")
	p.provider.err = errors.New("extension failed")
	_, err = p.GetAnime(ctx, customID(70))
	assert.EqualError(t, err, "extension failed")
	p.provider.err = nil

	p.client.fail("BaseAnimeByID", errFake)
	_, err = p.GetAnime(ctx, 22)
	assert.ErrorIs(t, err, errFake)

	// A hook error fails the read, also from the cache.
	p.hooks.OnGetAnime().BindFunc(func(hook_resolver.Resolver) error { return errors.New("hook failed") })
	_, err = p.GetAnime(ctx, 21)
	assert.EqualError(t, err, "hook failed")
	_, err = p.GetAnime(ctx, customID(7))
	assert.EqualError(t, err, "hook failed")
	p.client.fail("BaseAnimeByID", nil)
	_, err = p.GetAnime(ctx, 23)
	assert.EqualError(t, err, "hook failed")
}

// TestCharOtherReads locks the other single reads.
func TestCharOtherReads(t *testing.T) {
	p := newTestPlatform(t, false)
	ctx := context.Background()

	// By MAL id: never cached, never a custom source, with the "get anime" hook.
	_, err := p.GetAnimeByMalID(ctx, 5)
	require.NoError(t, err)
	a, err := p.GetAnimeByMalID(ctx, 5)
	require.NoError(t, err)
	assert.Equal(t, 1005, a.ID)
	assert.Equal(t, 2, p.client.count("BaseAnimeByMalID"))
	p.client.fail("BaseAnimeByMalID", errFake)
	_, err = p.GetAnimeByMalID(ctx, 5)
	assert.ErrorIs(t, err, errFake)

	// Details: never cached, with their hook; custom sources get the custom site URL.
	_, err = p.GetAnimeDetails(ctx, 21)
	require.NoError(t, err)
	d, err := p.GetAnimeDetails(ctx, 21)
	require.NoError(t, err)
	assert.Equal(t, "anilist details", *d.SiteURL)
	assert.Equal(t, 2, p.client.count("AnimeDetailsByID"))
	d, err = p.GetAnimeDetails(ctx, customID(7))
	require.NoError(t, err)
	assert.Equal(t, "ext_custom_source_"+fakeExtID+"|END|https://example.org/custom", *d.SiteURL)
	p.client.fail("AnimeDetailsByID", errFake)
	_, err = p.GetAnimeDetails(ctx, 21)
	assert.ErrorIs(t, err, errFake)

	// With relations: cached (4 h, 10 items), no hook.
	p.hooks.OnGetAnime().BindFunc(func(hook_resolver.Resolver) error { return errors.New("not used here") })
	_, err = p.GetAnimeWithRelations(ctx, 21)
	require.NoError(t, err)
	_, err = p.GetAnimeWithRelations(ctx, 21)
	require.NoError(t, err)
	assert.Equal(t, 1, p.client.count("CompleteAnimeByID"))
	r, err := p.GetAnimeWithRelations(ctx, customID(7))
	require.NoError(t, err)
	assert.Equal(t, customID(7), r.ID)
	p.provider.err = errors.New("extension failed")
	_, err = p.GetAnimeWithRelations(ctx, customID(70))
	assert.EqualError(t, err, "extension failed")
	_, err = p.GetAnimeDetails(ctx, customID(70))
	assert.EqualError(t, err, "extension failed")
	p.provider.err = nil
	p.client.fail("CompleteAnimeByID", errFake)
	_, err = p.GetAnimeWithRelations(ctx, 22)
	assert.ErrorIs(t, err, errFake)
	p.hooks.OnGetAnime().UnbindAll()

	// Manga: cached with the "get manga" hook; details: no cache and no hook at all.
	mangaHook := 0
	p.hooks.OnGetManga().BindFunc(func(e hook_resolver.Resolver) error { mangaHook++; return e.Next() })
	p.hooks.OnGetMangaDetails().BindFunc(func(hook_resolver.Resolver) error { return errors.New("never triggered") })
	_, err = p.GetManga(ctx, 30)
	require.NoError(t, err)
	_, err = p.GetManga(ctx, 30)
	require.NoError(t, err)
	assert.Equal(t, 1, p.client.count("BaseMangaByID"))
	assert.Equal(t, 2, mangaHook)
	m, err := p.GetManga(ctx, customID(8))
	require.NoError(t, err)
	assert.Equal(t, customID(8), m.ID)
	_, err = p.GetManga(ctx, customID(99))
	assert.EqualError(t, err, "no manga found")
	md, err := p.GetMangaDetails(ctx, 30)
	require.NoError(t, err)
	assert.Equal(t, "anilist manga details", *md.SiteURL)
	md, err = p.GetMangaDetails(ctx, customID(8))
	require.NoError(t, err)
	assert.Contains(t, *md.SiteURL, "ext_custom_source_")
	p.client.fail("BaseMangaByID", errFake)
	p.client.fail("MangaDetailsByID", errFake)
	_, err = p.GetManga(ctx, 31)
	assert.ErrorIs(t, err, errFake)
	_, err = p.GetMangaDetails(ctx, 31)
	assert.ErrorIs(t, err, errFake)

	// Studio: with its hook.
	p.hooks.OnGetStudioDetails().BindFunc(func(e hook_resolver.Resolver) error {
		e.(*platform.GetStudioDetailsEvent).Studio.Studio.Name = "from hook"
		return e.Next()
	})
	s, err := p.GetStudioDetails(ctx, 3)
	require.NoError(t, err)
	assert.Equal(t, "from hook", s.Studio.Name)
	p.client.fail("StudioDetails", errFake)
	_, err = p.GetStudioDetails(ctx, 3)
	assert.ErrorIs(t, err, errFake)
}

func listIDs(lists []*anilist.AnimeCollection_MediaListCollection_Lists) []string {
	ret := []string{}
	for _, l := range lists {
		s := "custom"
		if l.Status != nil {
			s = string(*l.Status)
		}
		for _, e := range l.Entries {
			s += " " + strconv.Itoa(e.Media.ID)
		}
		ret = append(ret, s)
	}
	return ret
}

// TestCharAnimeCollection locks the anime collection: fetched once and kept in memory, custom
// lists removed (kept in the "raw" one), custom source entries merged in, and four hooks.
func TestCharAnimeCollection(t *testing.T) {
	p := newTestPlatform(t, false)
	ctx := context.Background()
	p.client.animeCollection.MediaListCollection.Lists = []*anilist.AnimeCollection_MediaListCollection_Lists{
		animeList(new(anilist.MediaListStatusCurrent), animeEntry(21)),
		animeList(nil, animeEntry(22)), // a custom list
		animeList(new(anilist.MediaListStatusPlanning), animeEntry(23)),
	}
	// A saved custom source entry (Watching, progress 2).
	require.NoError(t, p.GetCustomSourceManager().UpdateEntry(ctx, customID(7), new(anilist.MediaListStatusCurrent), nil, new(2), nil, nil))

	hooks := map[string]int{}
	count := func(name string) func(hook_resolver.Resolver) error {
		return func(e hook_resolver.Resolver) error { hooks[name]++; return e.Next() }
	}
	p.hooks.OnGetAnimeCollection().BindFunc(count("fresh"))
	p.hooks.OnGetRawAnimeCollection().BindFunc(count("raw fresh"))
	p.hooks.OnGetCachedAnimeCollection().BindFunc(count("cached"))
	p.hooks.OnGetCachedRawAnimeCollection().BindFunc(count("raw cached"))
	p.SetUsername("alice")

	coll, err := p.GetAnimeCollection(ctx, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"CURRENT 21 " + strconv.Itoa(customID(7)), "PLANNING 23"}, listIDs(coll.MediaListCollection.Lists))
	assert.Equal(t, "alice", *p.client.userNames[0])
	assert.Equal(t, map[string]int{"fresh": 1}, hooks)
	merged := coll.MediaListCollection.Lists[0].Entries[1]
	assert.Equal(t, customID(7), merged.ID, "a merged entry's id is the media id")
	assert.Equal(t, 2, *merged.Progress)

	raw, err := p.GetRawAnimeCollection(ctx, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"CURRENT 21 " + strconv.Itoa(customID(7)), "custom 22", "PLANNING 23"}, listIDs(raw.MediaListCollection.Lists))
	assert.Same(t, coll.MediaListCollection.Lists[0], raw.MediaListCollection.Lists[0], "the two share their list objects")
	assert.Equal(t, 1, p.client.count("AnimeCollection"), "both come from the same fetch")
	assert.Equal(t, 1, hooks["raw cached"])

	_, err = p.GetAnimeCollection(ctx, false)
	require.NoError(t, err)
	assert.Equal(t, 1, hooks["cached"])
	assert.Equal(t, 1, p.client.count("AnimeCollection"))

	// bypassCache fetches again; RefreshAnimeCollection fetches and runs both fresh hooks.
	_, err = p.GetAnimeCollection(ctx, true)
	require.NoError(t, err)
	_, err = p.GetRawAnimeCollection(ctx, true)
	require.NoError(t, err)
	_, err = p.RefreshAnimeCollection(ctx)
	require.NoError(t, err)
	assert.Equal(t, 4, p.client.count("AnimeCollection"))
	assert.Equal(t, 3, hooks["fresh"])
	assert.Equal(t, 2, hooks["raw fresh"])

	// A failed fetch returns the error and keeps the collection already in memory.
	p.client.fail("AnimeCollection", errFake)
	_, err = p.GetAnimeCollection(ctx, true)
	assert.ErrorIs(t, err, errFake)
	_, err = p.RefreshAnimeCollection(ctx)
	assert.ErrorIs(t, err, errFake)
	_, err = p.GetRawAnimeCollection(ctx, true)
	assert.ErrorIs(t, err, errFake)
	coll, err = p.GetAnimeCollection(ctx, false)
	require.NoError(t, err)
	assert.Len(t, coll.MediaListCollection.Lists, 2)
	p.client.fail("AnimeCollection", nil)

	// Hook errors.
	p.hooks.OnGetCachedAnimeCollection().BindFunc(func(hook_resolver.Resolver) error { return errors.New("cached hook") })
	_, err = p.GetAnimeCollection(ctx, false)
	assert.EqualError(t, err, "cached hook")
	p.hooks.OnGetCachedRawAnimeCollection().BindFunc(func(hook_resolver.Resolver) error { return errors.New("raw cached hook") })
	_, err = p.GetRawAnimeCollection(ctx, false)
	assert.EqualError(t, err, "raw cached hook")
	p.hooks.OnGetRawAnimeCollection().BindFunc(func(hook_resolver.Resolver) error { return errors.New("raw hook") })
	_, err = p.GetRawAnimeCollection(ctx, true)
	assert.EqualError(t, err, "raw hook")
	_, err = p.RefreshAnimeCollection(ctx)
	assert.EqualError(t, err, "raw hook")
	p.hooks.OnGetAnimeCollection().BindFunc(func(hook_resolver.Resolver) error { return errors.New("fresh hook") })
	_, err = p.GetAnimeCollection(ctx, true)
	assert.EqualError(t, err, "fresh hook")
	_, err = p.RefreshAnimeCollection(ctx)
	assert.EqualError(t, err, "fresh hook")

	// Without a user name: nil, nil everywhere.
	p.username = mo.None[string]()
	for _, get := range []func() (*anilist.AnimeCollection, error){
		func() (*anilist.AnimeCollection, error) { return p.GetAnimeCollection(ctx, true) },
		func() (*anilist.AnimeCollection, error) { return p.GetRawAnimeCollection(ctx, true) },
		func() (*anilist.AnimeCollection, error) { return p.RefreshAnimeCollection(ctx) },
	} {
		c, err := get()
		assert.NoError(t, err)
		assert.Nil(t, c)
	}
	rel, err := p.GetAnimeCollectionWithRelations(ctx)
	assert.NoError(t, err)
	assert.Nil(t, rel)
	assert.EqualError(t, p.refreshAnimeCollection(ctx), "anilist: Username is not set")
}

// TestCharMangaCollection: like anime, and novels are removed from both copies.
func TestCharMangaCollection(t *testing.T) {
	p := newTestPlatform(t, false)
	ctx := context.Background()
	entry := func(id int, format anilist.MediaFormat) *anilist.MangaCollection_MediaListCollection_Lists_Entries {
		return &anilist.MangaCollection_MediaListCollection_Lists_Entries{Media: &anilist.BaseManga{ID: id, Format: new(format)}}
	}
	p.client.mangaCollection.MediaListCollection.Lists = []*anilist.MangaCollection_MediaListCollection_Lists{
		{Status: new(anilist.MediaListStatusCurrent), Entries: []*anilist.MangaCollection_MediaListCollection_Lists_Entries{entry(30, anilist.MediaFormatManga), entry(31, anilist.MediaFormatNovel)}},
		{Status: nil, Entries: []*anilist.MangaCollection_MediaListCollection_Lists_Entries{entry(32, anilist.MediaFormatNovel), entry(33, anilist.MediaFormatOneShot)}},
	}
	require.NoError(t, p.GetCustomSourceManager().UpdateEntry(ctx, customID(8), new(anilist.MediaListStatusPlanning), nil, nil, nil, nil))
	hooks := map[string]int{}
	count := func(name string) func(hook_resolver.Resolver) error {
		return func(e hook_resolver.Resolver) error { hooks[name]++; return e.Next() }
	}
	p.hooks.OnGetMangaCollection().BindFunc(count("fresh"))
	p.hooks.OnGetRawMangaCollection().BindFunc(count("raw fresh"))
	p.hooks.OnGetCachedMangaCollection().BindFunc(count("cached"))
	p.hooks.OnGetCachedRawMangaCollection().BindFunc(count("raw cached"))

	c, err := p.GetMangaCollection(ctx, false)
	require.NoError(t, err)
	assert.Nil(t, c, "no user name")
	p.SetUsername("alice")

	c, err = p.GetMangaCollection(ctx, false)
	require.NoError(t, err)
	require.Len(t, c.MediaListCollection.Lists, 2)
	assert.Len(t, c.MediaListCollection.Lists[0].Entries, 1, "the novel is removed")
	assert.Equal(t, anilist.MediaListStatusPlanning, *c.MediaListCollection.Lists[1].Status, "custom source entries in a new list")
	raw, err := p.GetRawMangaCollection(ctx, false)
	require.NoError(t, err)
	require.Len(t, raw.MediaListCollection.Lists, 3)
	assert.Equal(t, 33, raw.MediaListCollection.Lists[1].Entries[0].Media.ID, "novels removed from the raw copy too")
	assert.Len(t, raw.MediaListCollection.Lists[1].Entries, 1)

	_, err = p.GetMangaCollection(ctx, false)
	require.NoError(t, err)
	_, err = p.RefreshMangaCollection(ctx)
	require.NoError(t, err)
	_, err = p.GetRawMangaCollection(ctx, true)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"fresh": 2, "raw fresh": 2, "cached": 1, "raw cached": 1}, hooks)
	assert.Equal(t, 3, p.client.count("MangaCollection"))

	p.client.fail("MangaCollection", errFake)
	_, err = p.GetMangaCollection(ctx, true)
	assert.ErrorIs(t, err, errFake)
	_, err = p.GetRawMangaCollection(ctx, true)
	assert.ErrorIs(t, err, errFake)
	_, err = p.RefreshMangaCollection(ctx)
	assert.ErrorIs(t, err, errFake)
	p.client.fail("MangaCollection", nil)

	p.hooks.OnGetCachedMangaCollection().BindFunc(func(hook_resolver.Resolver) error { return errors.New("h1") })
	_, err = p.GetMangaCollection(ctx, false)
	assert.EqualError(t, err, "h1")
	p.hooks.OnGetCachedRawMangaCollection().BindFunc(func(hook_resolver.Resolver) error { return errors.New("h2") })
	_, err = p.GetRawMangaCollection(ctx, false)
	assert.EqualError(t, err, "h2")
	p.hooks.OnGetRawMangaCollection().BindFunc(func(hook_resolver.Resolver) error { return errors.New("h3") })
	_, err = p.GetRawMangaCollection(ctx, true)
	assert.EqualError(t, err, "h3")
	_, err = p.RefreshMangaCollection(ctx)
	assert.EqualError(t, err, "h3")
	p.hooks.OnGetMangaCollection().BindFunc(func(hook_resolver.Resolver) error { return errors.New("h4") })
	_, err = p.GetMangaCollection(ctx, true)
	assert.EqualError(t, err, "h4")
	_, err = p.RefreshMangaCollection(ctx)
	assert.EqualError(t, err, "h4")

	p.username = mo.None[string]()
	c, err = p.GetRawMangaCollection(ctx, true)
	assert.NoError(t, err)
	assert.Nil(t, c)
	c, err = p.RefreshMangaCollection(ctx)
	assert.NoError(t, err)
	assert.Nil(t, c)
	assert.EqualError(t, p.refreshMangaCollection(ctx), "anilist: Username is not set")
}

// TestCharUpdateEntryProgress locks the progress update: status CURRENT, REPEATING if the
// anime is in the repeating list of the collection in memory, COMPLETED when the progress
// reaches the total (which wins over REPEATING), and the progress capped at the total.
func TestCharUpdateEntryProgress(t *testing.T) {
	p := newTestPlatform(t, false)
	ctx := context.Background()

	tests := []struct {
		name     string
		loadColl bool
		mediaID  int
		progress int
		total    *int
		want     progressCall
	}{
		{"watching", false, 21, 3, new(12), progressCall{21, 3, anilist.MediaListStatusCurrent}},
		{"no total", false, 21, 30, nil, progressCall{21, 30, anilist.MediaListStatusCurrent}},
		{"total 0", false, 21, 30, new(0), progressCall{21, 30, anilist.MediaListStatusCurrent}},
		{"last episode", false, 21, 12, new(12), progressCall{21, 12, anilist.MediaListStatusCompleted}},
		{"past the end", false, 21, 15, new(12), progressCall{21, 12, anilist.MediaListStatusCompleted}},
		{"repeating, collection not loaded", false, 25, 3, new(12), progressCall{25, 3, anilist.MediaListStatusCurrent}},
		{"repeating", true, 25, 3, new(12), progressCall{25, 3, anilist.MediaListStatusRepeating}},
		{"repeating, last episode", true, 25, 12, new(12), progressCall{25, 12, anilist.MediaListStatusCompleted}},
	}
	p.client.animeCollection.MediaListCollection.Lists = []*anilist.AnimeCollection_MediaListCollection_Lists{
		animeList(new(anilist.MediaListStatusRepeating), animeEntry(25)),
	}
	for _, tt := range tests {
		if tt.loadColl {
			p.SetUsername("alice")
			_, err := p.GetRawAnimeCollection(ctx, true)
			require.NoError(t, err)
		}
		require.NoError(t, p.UpdateEntryProgress(ctx, tt.mediaID, tt.progress, tt.total), tt.name)
		assert.Equal(t, tt.want, p.client.progressCalls[len(p.client.progressCalls)-1], tt.name)
	}

	// Hooks: a pre hook can change the event; prevented: nothing sent.
	p.hooks.OnPreUpdateEntryProgress().BindFunc(func(e hook_resolver.Resolver) error {
		ev := e.(*platform.PreUpdateEntryProgressEvent)
		*ev.Progress = 5
		*ev.Status = anilist.MediaListStatusPaused
		return e.Next()
	})
	require.NoError(t, p.UpdateEntryProgress(ctx, 21, 3, nil))
	assert.Equal(t, progressCall{21, 5, anilist.MediaListStatusPaused}, p.client.progressCalls[len(p.client.progressCalls)-1])
	p.hooks.OnPreUpdateEntryProgress().UnbindAll()
	// Regression test for #192: a pre hook's error stops the update and is returned (it was
	// ignored and the progress was still sent).
	p.hooks.OnPreUpdateEntryProgress().BindFunc(func(hook_resolver.Resolver) error { return errors.New("stopped by a plugin") })
	before := len(p.client.progressCalls)
	assert.EqualError(t, p.UpdateEntryProgress(ctx, 21, 3, nil), "stopped by a plugin")
	assert.Len(t, p.client.progressCalls, before, "nothing sent")
	p.hooks.OnPreUpdateEntryProgress().UnbindAll()
	p.hooks.OnPreUpdateEntryProgress().BindFunc(func(e hook_resolver.Resolver) error { e.PreventDefault(); return e.Next() })
	n := len(p.client.progressCalls)
	require.NoError(t, p.UpdateEntryProgress(ctx, 21, 3, nil))
	assert.Len(t, p.client.progressCalls, n)
	p.hooks.OnPreUpdateEntryProgress().UnbindAll()

	p.client.fail("UpdateMediaListEntryProgress", errFake)
	assert.ErrorIs(t, p.UpdateEntryProgress(ctx, 21, 3, nil), errFake)
	p.client.fail("UpdateMediaListEntryProgress", nil)

	// A custom source entry is saved by the extension manager, not sent to AniList; there,
	// the progress reaching the total also completes it.
	require.NoError(t, p.UpdateEntryProgress(ctx, customID(7), 12, new(12)))
	entries, ok := p.GetCustomSourceManager().GetCustomSourceAnimeEntries()
	require.True(t, ok)
	assert.Equal(t, anilist.MediaListStatusCompleted, *entries[fakeExtID][7].Status)
	assert.Equal(t, 12, *entries[fakeExtID][7].Progress)
	assert.Len(t, p.client.progressCalls, n)
}

// TestCharUpdateEntryRepeatDelete locks the other list changes and their custom source routing.
func TestCharUpdateEntryRepeatDelete(t *testing.T) {
	p := newTestPlatform(t, false)
	ctx := context.Background()

	// UpdateEntry: the pre hook's changes are sent; the custom source path uses the ORIGINAL
	// media id, AniList the hook's.
	p.hooks.OnPreUpdateEntry().BindFunc(func(e hook_resolver.Resolver) error {
		ev := e.(*platform.PreUpdateEntryEvent)
		ev.MediaID = new(*ev.MediaID + 1)
		*ev.ScoreRaw = 90
		return e.Next()
	})
	require.NoError(t, p.UpdateEntry(ctx, 21, new(anilist.MediaListStatusPlanning), new(50), new(0), nil, nil))
	require.Len(t, p.client.entryCalls, 1)
	assert.Equal(t, 22, p.client.entryCalls[0].MediaID, "the hook's id")
	assert.Equal(t, 90, *p.client.entryCalls[0].ScoreRaw)
	require.NoError(t, p.UpdateEntry(ctx, customID(7), new(anilist.MediaListStatusPlanning), new(50), nil, nil, nil))
	assert.Len(t, p.client.entryCalls, 1, "custom source: not sent to AniList")
	entries, _ := p.GetCustomSourceManager().GetCustomSourceAnimeEntries()
	assert.Equal(t, 90.0, *entries[fakeExtID][7].Score, "the hook's score, the original id")
	p.hooks.OnPreUpdateEntry().UnbindAll()
	p.client.fail("UpdateMediaListEntry", errFake)
	assert.ErrorIs(t, p.UpdateEntry(ctx, 21, nil, nil, nil, nil, nil), errFake)
	p.client.fail("UpdateMediaListEntry", nil)

	// Repeat.
	require.NoError(t, p.UpdateEntryRepeat(ctx, 21, 2))
	assert.Equal(t, [][2]int{{21, 2}}, p.client.repeatCalls)
	require.NoError(t, p.UpdateEntryRepeat(ctx, customID(7), 4))
	entries, _ = p.GetCustomSourceManager().GetCustomSourceAnimeEntries()
	assert.Equal(t, 4, *entries[fakeExtID][7].Repeat)
	assert.Len(t, p.client.repeatCalls, 1)
	p.client.fail("UpdateMediaListEntryRepeat", errFake)
	assert.ErrorIs(t, p.UpdateEntryRepeat(ctx, 21, 2), errFake)

	// Delete: AniList by entry id (the media id isn't sent); custom sources by media id.
	require.NoError(t, p.DeleteEntry(ctx, 21, 121))
	assert.Equal(t, []int{121}, p.client.deleteCalls)
	require.NoError(t, p.DeleteEntry(ctx, customID(7), 0))
	entries, _ = p.GetCustomSourceManager().GetCustomSourceAnimeEntries()
	assert.NotContains(t, entries[fakeExtID], 7)
	assert.EqualError(t, p.DeleteEntry(ctx, customID(7), 0), "custom source entry not found")
	p.client.fail("DeleteEntry", errFake)
	assert.ErrorIs(t, p.DeleteEntry(ctx, 21, 121), errFake)

	// A pre hook can prevent any of them.
	p.client.fail("DeleteEntry", nil)
	p.hooks.OnPreDeleteEntry().BindFunc(func(e hook_resolver.Resolver) error { e.PreventDefault(); return e.Next() })
	p.hooks.OnPreUpdateEntryRepeat().BindFunc(func(e hook_resolver.Resolver) error { e.PreventDefault(); return e.Next() })
	p.hooks.OnPreUpdateEntry().BindFunc(func(e hook_resolver.Resolver) error { e.PreventDefault(); return e.Next() })
	require.NoError(t, p.DeleteEntry(ctx, 21, 121))
	require.NoError(t, p.UpdateEntryRepeat(ctx, 21, 2))
	require.NoError(t, p.UpdateEntry(ctx, 21, nil, nil, nil, nil, nil))
	assert.Len(t, p.client.deleteCalls, 1)
	assert.Len(t, p.client.entryCalls, 1)
}

// TestCharAddMediaToCollection: each id is added to Planning (score 0, progress 0), one per
// second; failures are only logged and the call always succeeds.
func TestCharAddMediaToCollection(t *testing.T) {
	p := newTestPlatform(t, false)
	ctx := context.Background()

	require.NoError(t, p.AddMediaToCollection(ctx, nil))
	assert.Zero(t, p.client.count("UpdateMediaListEntry"))

	p.client.fail("UpdateMediaListEntry", errFake)
	require.NoError(t, p.AddMediaToCollection(ctx, []int{21, customID(7)}), "errors are only logged")
	assert.Equal(t, 1, p.client.count("UpdateMediaListEntry"), "the custom source id is not sent to AniList")
	entries, _ := p.GetCustomSourceManager().GetCustomSourceAnimeEntries()
	require.Contains(t, entries[fakeExtID], 7)
	assert.Equal(t, anilist.MediaListStatusPlanning, *entries[fakeExtID][7].Status)

	p.client.fail("UpdateMediaListEntry", nil)
	require.NoError(t, p.AddMediaToCollection(ctx, []int{21}))
	call := p.client.entryCalls[0]
	assert.Equal(t, 21, call.MediaID)
	assert.Equal(t, anilist.MediaListStatusPlanning, *call.Status)
	assert.Equal(t, 0, *call.ScoreRaw)
	assert.Equal(t, 0, *call.Progress)

	// A custom id whose extension is gone: logged only.
	require.NoError(t, p.AddMediaToCollection(ctx, []int{customIDFor(9, 1)}))
}

// TestCharStatsAndSchedule: both need a user name (the test fixture client is not enough);
// the schedule is built from the collection in memory.
func TestCharStatsAndSchedule(t *testing.T) {
	p := newTestPlatform(t, false)
	ctx := context.Background()

	_, err := p.GetViewerStats(ctx)
	assert.EqualError(t, err, "anilist: Username is not set")
	_, err = p.GetAnimeAiringSchedule(ctx)
	assert.EqualError(t, err, "anilist: Username is not set")
	p.useFixtureCollections = true
	_, err = p.GetViewerStats(ctx)
	assert.EqualError(t, err, "anilist: Username is not set", "the fixture client doesn't count here")
	p.useFixtureCollections = false

	p.SetUsername("alice")
	_, err = p.GetViewerStats(ctx)
	require.NoError(t, err)
	p.client.fail("ViewerStats", errFake)
	_, err = p.GetViewerStats(ctx)
	assert.ErrorIs(t, err, errFake)

	p.client.animeCollection.MediaListCollection.Lists = []*anilist.AnimeCollection_MediaListCollection_Lists{
		animeList(new(anilist.MediaListStatusCurrent), animeEntry(21), animeEntry(22)),
	}
	s, err := p.GetAnimeAiringSchedule(ctx)
	require.NoError(t, err)
	ids := []int{}
	for _, m := range s.Ongoing.Media {
		ids = append(ids, m.ID)
	}
	sort.Ints(ids)
	assert.Equal(t, []int{21, 22}, ids)
	_, err = p.GetAnimeAiringSchedule(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, p.client.count("AnimeCollection"), "the collection in memory is used")

	p.client.fail("AnimeCollection", errFake)
	p.animeCollection = mo.None[*anilist.AnimeCollection]()
	_, err = p.GetAnimeAiringSchedule(ctx)
	assert.ErrorIs(t, err, errFake)

	p.client.fail("AnimeCollectionWithRelations", errFake)
	_, err = p.GetAnimeCollectionWithRelations(ctx)
	assert.ErrorIs(t, err, errFake)
	p.client.fail("AnimeCollectionWithRelations", nil)
	rel, err := p.GetAnimeCollectionWithRelations(ctx)
	require.NoError(t, err)
	assert.NotNil(t, rel)
}

// TestCharPlatformThroughTheCacheLayer: with the caches in place (as in the app), a progress
// update goes through the cache layer and a read is cached by the catalog cache.
func TestCharPlatformThroughTheCacheLayer(t *testing.T) {
	p := newTestPlatform(t, true)
	ctx := context.Background()
	_, err := p.GetAnime(ctx, 21)
	require.NoError(t, err)
	require.NoError(t, p.UpdateEntryProgress(ctx, 21, 2, new(12)))
	assert.Equal(t, 1, p.client.count("BaseAnimeByID"))
	assert.Equal(t, 1, p.client.count("UpdateMediaListEntryProgress"))
	assert.Equal(t, p.client.cacheDir, p.GetAnilistClient().GetCacheDir())

	// Two-level catalog cache (PLAN §8.8): with the platform's own memory cache emptied, the
	// anime comes from the catalog cache, not from AniList (network first: 2 calls).
	p.ClearCache()
	_, err = p.GetAnime(ctx, 21)
	require.NoError(t, err)
	assert.Equal(t, 1, p.client.count("BaseAnimeByID"), "cache first")
}
