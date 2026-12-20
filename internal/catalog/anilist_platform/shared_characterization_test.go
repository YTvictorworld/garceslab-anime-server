package anilist_platform

import (
	"context"
	"errors"
	"seanime/internal/catalog/customsource"
	"seanime/internal/hook"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	extbank "seanime/internal/modules/extensions/application/bank"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"seanime/internal/util/result"
	"testing"
	"time"

	"github.com/gqlgo/gqlgenc/clientv2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func useCharHookManager(t *testing.T) hook.Manager {
	t.Helper()
	prev := hook.GlobalHookManager
	hm := hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()})
	hook.SetGlobalHookManager(hm)
	t.Cleanup(func() { hook.SetGlobalHookManager(prev) })
	return hm
}

// newBareHelper is a PlatformHelper without a custom source manager (what the helper does
// when no manager could be made).
func newBareHelper() *PlatformHelper {
	return &PlatformHelper{
		logger:             util.NewLogger(),
		baseAnimeCache:     result.NewBoundedCache[int, *anilist.BaseAnime](50),
		baseMangaCache:     result.NewBoundedCache[int, *anilist.BaseManga](50),
		completeAnimeCache: result.NewBoundedCache[int, *anilist.CompleteAnime](10),
	}
}

func scheduleEntry(mediaID int, endYear, endMonth *int) *anilist.AnimeCollection_MediaListCollection_Lists_Entries {
	media := &anilist.BaseAnime{ID: mediaID}
	if endYear != nil || endMonth != nil {
		media.EndDate = &anilist.BaseAnime_EndDate{Year: endYear, Month: endMonth}
	}
	return &anilist.AnimeCollection_MediaListCollection_Lists_Entries{Media: media}
}

// TestCharBuildAnimeAiringSchedule locks how the schedule is built: one request with every
// AniList id of the collection (custom sources left out) and the previous, current and next
// season; then a second request for the collection's anime the first answer didn't include,
// unless they ended more than 2 months ago; those are added to "ongoing next".
func TestCharBuildAnimeAiringSchedule(t *testing.T) {
	h := newBareHelper()
	ctx := context.Background()
	now := time.Now()
	thisYear, thisMonth := now.Year(), int(now.Month())
	customID := customsource.GenerateMediaId(1, 5)

	collection := &anilist.AnimeCollection{MediaListCollection: &anilist.AnimeCollection_MediaListCollection{
		Lists: []*anilist.AnimeCollection_MediaListCollection_Lists{
			{Status: new(anilist.MediaListStatusCurrent), Entries: []*anilist.AnimeCollection_MediaListCollection_Lists_Entries{
				scheduleEntry(21, nil, nil), // no end date
				scheduleEntry(22, nil, nil),
				scheduleEntry(customID, nil, nil),
			}},
			{Status: new(anilist.MediaListStatusCompleted), Entries: []*anilist.AnimeCollection_MediaListCollection_Lists_Entries{
				scheduleEntry(23, new(2000), new(1)),             // ended long ago
				scheduleEntry(24, new(thisYear), new(thisMonth)), // ends this month
				scheduleEntry(25, new(thisYear), nil),            // year without month: treated as no end date
				scheduleEntry(21, nil, nil),                      // the same anime in two lists
			}},
		},
	}}

	client := newCharClient(t)
	client.schedule = &anilist.AnimeAiringSchedule{
		Ongoing:  &anilist.AnimeAiringSchedule_Ongoing{Media: []*anilist.AnimeSchedule{{ID: 22}, nil}},
		Upcoming: &anilist.AnimeAiringSchedule_Upcoming{Media: []*anilist.AnimeSchedule{{ID: 99}}},
	}
	client.scheduleRaw = &anilist.AnimeAiringScheduleRaw{Page: &anilist.AnimeAiringScheduleRaw_Page{Media: []*anilist.AnimeSchedule{nil, {ID: 21}, {ID: 24}}}}

	got, err := h.BuildAnimeAiringSchedule(ctx, collection, client)
	require.NoError(t, err)

	cur, curY := anilist.GetSeasonInfo(now, anilist.GetSeasonKindCurrent)
	prev, prevY := anilist.GetSeasonInfo(now, anilist.GetSeasonKindPrevious)
	next, nextY := anilist.GetSeasonInfo(now, anilist.GetSeasonKindNext)
	require.Len(t, client.scheduleSeasons, 1)
	assert.Equal(t, string(cur)+" "+itoaChar(curY)+" "+string(prev)+" "+itoaChar(prevY)+" "+string(next)+" "+itoaChar(nextY), client.scheduleSeasons[0])

	assert.Equal(t, [][]int{{21, 22, 23, 24, 25, 21}}, client.scheduleIDs, "collection order, duplicates kept")
	assert.Equal(t, [][]int{{21, 24, 25, 21}}, client.scheduleRawIDs, "missing ones, not ended more than 2 months ago")
	require.NotNil(t, got.OngoingNext, "created for the extra answers")
	assert.Equal(t, []int{21, 24}, []int{got.OngoingNext.Media[0].ID, got.OngoingNext.Media[1].ID}, "nil answers skipped")
	assert.Same(t, client.schedule, got, "the first answer, completed in place")

	// Nothing missing: no second request; an existing "ongoing next" is appended to.
	client.schedule = &anilist.AnimeAiringSchedule{OngoingNext: &anilist.AnimeAiringSchedule_OngoingNext{Media: []*anilist.AnimeSchedule{{ID: 22}}}}
	_, err = h.BuildAnimeAiringSchedule(ctx, &anilist.AnimeCollection{MediaListCollection: &anilist.AnimeCollection_MediaListCollection{
		Lists: []*anilist.AnimeCollection_MediaListCollection_Lists{{Entries: []*anilist.AnimeCollection_MediaListCollection_Lists_Entries{scheduleEntry(22, nil, nil)}}},
	}}, client)
	require.NoError(t, err)
	assert.Len(t, client.scheduleRawIDs, 1)

	client.schedule = &anilist.AnimeAiringSchedule{OngoingNext: &anilist.AnimeAiringSchedule_OngoingNext{Media: []*anilist.AnimeSchedule{{ID: 22}}}}
	got, err = h.BuildAnimeAiringSchedule(ctx, &anilist.AnimeCollection{MediaListCollection: &anilist.AnimeCollection_MediaListCollection{
		Lists: []*anilist.AnimeCollection_MediaListCollection_Lists{{Entries: []*anilist.AnimeCollection_MediaListCollection_Lists_Entries{scheduleEntry(21, nil, nil)}}},
	}}, client)
	require.NoError(t, err)
	assert.Equal(t, []int{22, 21, 24}, []int{got.OngoingNext.Media[0].ID, got.OngoingNext.Media[1].ID, got.OngoingNext.Media[2].ID})

	// Errors of either request are returned.
	client.failNext("AnimeAiringSchedule", errFakeNetworkDown)
	_, err = h.BuildAnimeAiringSchedule(ctx, collection, client)
	assert.ErrorIs(t, err, errFakeNetworkDown)
	client.schedule = &anilist.AnimeAiringSchedule{}
	client.down.Store(false)
	failing := &failingRawClient{charClient: client}
	_, err = h.BuildAnimeAiringSchedule(ctx, collection, failing)
	assert.EqualError(t, err, "raw failed")
}

type failingRawClient struct{ *charClient }

func (f *failingRawClient) AnimeAiringScheduleRaw(context.Context, []*int, ...clientv2.RequestInterceptor) (*anilist.AnimeAiringScheduleRaw, error) {
	return nil, errors.New("raw failed")
}

func itoaChar(i int) string {
	return time.Date(i, 1, 1, 0, 0, 0, 0, time.UTC).Format("2006")
}

// TestCharPlatformHelperHooks locks the hook events around list changes and reads.
func TestCharPlatformHelperHooks(t *testing.T) {
	hm := useCharHookManager(t)
	h := newBareHelper()
	ctx := context.Background()

	t.Run("update entry", func(t *testing.T) {
		var seenProgress int
		var post *platform.PostUpdateEntryEvent
		pre := hm.OnPreUpdateEntry().BindFunc(func(e hook_resolver.Resolver) error {
			ev := e.(*platform.PreUpdateEntryEvent)
			*ev.Progress = 9
			ev.MediaID = new(777) // the post event still gets the original id
			return e.Next()
		})
		postID := hm.OnPostUpdateEntry().BindFunc(func(e hook_resolver.Resolver) error {
			post = e.(*platform.PostUpdateEntryEvent)
			return e.Next()
		})
		err := h.TriggerUpdateEntryHooks(ctx, 21, new(anilist.MediaListStatusCurrent), nil, new(3), nil, nil, func(ev *platform.PreUpdateEntryEvent) error {
			seenProgress = *ev.Progress
			assert.Equal(t, 777, *ev.MediaID)
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, 9, seenProgress)
		assert.Equal(t, 21, *post.MediaID)
		hm.OnPreUpdateEntry().Unbind(pre)

		// The update's error is returned and the post hook doesn't run.
		post = nil
		err = h.TriggerUpdateEntryHooks(ctx, 21, nil, nil, nil, nil, nil, func(*platform.PreUpdateEntryEvent) error { return errors.New("update failed") })
		assert.EqualError(t, err, "update failed")
		assert.Nil(t, post)
		hm.OnPostUpdateEntry().Unbind(postID)

		// A post hook error is returned (after the update ran).
		hm.OnPostUpdateEntry().BindFunc(func(hook_resolver.Resolver) error { return errors.New("post failed") })
		ran := false
		err = h.TriggerUpdateEntryHooks(ctx, 21, nil, nil, nil, nil, nil, func(*platform.PreUpdateEntryEvent) error { ran = true; return nil })
		assert.EqualError(t, err, "post failed")
		assert.True(t, ran)
		hm.OnPostUpdateEntry().UnbindAll()

		// Prevented: no update, no error.
		hm.OnPreUpdateEntry().BindFunc(func(e hook_resolver.Resolver) error { e.PreventDefault(); return e.Next() })
		ran = false
		require.NoError(t, h.TriggerUpdateEntryHooks(ctx, 21, nil, nil, nil, nil, nil, func(*platform.PreUpdateEntryEvent) error { ran = true; return nil }))
		assert.False(t, ran)
		hm.OnPreUpdateEntry().UnbindAll()

		// A pre hook error stops everything.
		hm.OnPreUpdateEntry().BindFunc(func(hook_resolver.Resolver) error { return errors.New("pre failed") })
		ran = false
		assert.EqualError(t, h.TriggerUpdateEntryHooks(ctx, 21, nil, nil, nil, nil, nil, func(*platform.PreUpdateEntryEvent) error { ran = true; return nil }), "pre failed")
		assert.False(t, ran)
		hm.OnPreUpdateEntry().UnbindAll()
	})

	t.Run("update progress", func(t *testing.T) {
		// The status starts as CURRENT.
		var status anilist.MediaListStatus
		var total *int
		err := h.TriggerUpdateEntryProgressHooks(ctx, 21, 4, new(12), func(ev *platform.PreUpdateEntryProgressEvent) error {
			status = *ev.Status
			total = ev.TotalCount
			assert.Equal(t, 4, *ev.Progress)
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, anilist.MediaListStatusCurrent, status)
		assert.Equal(t, 12, *total)

		// Regression test for #192: the hooks' errors are returned like the other list
		// changes' (they were ignored). A pre hook error stops everything.
		hm.OnPreUpdateEntryProgress().BindFunc(func(hook_resolver.Resolver) error { return errors.New("pre failed") })
		ran := false
		assert.EqualError(t, h.TriggerUpdateEntryProgressHooks(ctx, 21, 4, nil, func(*platform.PreUpdateEntryProgressEvent) error { ran = true; return nil }), "pre failed")
		assert.False(t, ran)
		hm.OnPreUpdateEntryProgress().UnbindAll()
		// A post hook error is returned (after the update ran).
		hm.OnPostUpdateEntryProgress().BindFunc(func(hook_resolver.Resolver) error { return errors.New("post failed") })
		ran = false
		assert.EqualError(t, h.TriggerUpdateEntryProgressHooks(ctx, 21, 4, nil, func(*platform.PreUpdateEntryProgressEvent) error { ran = true; return nil }), "post failed")
		assert.True(t, ran)
		hm.OnPostUpdateEntryProgress().UnbindAll()

		assert.EqualError(t, h.TriggerUpdateEntryProgressHooks(ctx, 21, 4, nil, func(*platform.PreUpdateEntryProgressEvent) error { return errors.New("update failed") }), "update failed")

		hm.OnPreUpdateEntryProgress().BindFunc(func(e hook_resolver.Resolver) error { e.PreventDefault(); return e.Next() })
		ran = false
		require.NoError(t, h.TriggerUpdateEntryProgressHooks(ctx, 21, 4, nil, func(*platform.PreUpdateEntryProgressEvent) error { ran = true; return nil }))
		assert.False(t, ran)
		hm.OnPreUpdateEntryProgress().UnbindAll()
	})

	t.Run("update repeat", func(t *testing.T) {
		var post *platform.PostUpdateEntryRepeatEvent
		hm.OnPreUpdateEntryRepeat().BindFunc(func(e hook_resolver.Resolver) error {
			*e.(*platform.PreUpdateEntryRepeatEvent).Repeat = 3
			return e.Next()
		})
		hm.OnPostUpdateEntryRepeat().BindFunc(func(e hook_resolver.Resolver) error {
			post = e.(*platform.PostUpdateEntryRepeatEvent)
			return e.Next()
		})
		var repeat int
		require.NoError(t, h.TriggerUpdateEntryRepeatHooks(ctx, 21, 1, func(ev *platform.PreUpdateEntryRepeatEvent) error { repeat = *ev.Repeat; return nil }))
		assert.Equal(t, 3, repeat)
		assert.Equal(t, 21, *post.MediaID)
		assert.EqualError(t, h.TriggerUpdateEntryRepeatHooks(ctx, 21, 1, func(*platform.PreUpdateEntryRepeatEvent) error { return errors.New("update failed") }), "update failed")
		hm.OnPreUpdateEntryRepeat().UnbindAll()
		hm.OnPostUpdateEntryRepeat().UnbindAll()

		hm.OnPreUpdateEntryRepeat().BindFunc(func(e hook_resolver.Resolver) error { e.PreventDefault(); return e.Next() })
		require.NoError(t, h.TriggerUpdateEntryRepeatHooks(ctx, 21, 1, func(*platform.PreUpdateEntryRepeatEvent) error { return errors.New("not called") }))
		hm.OnPreUpdateEntryRepeat().UnbindAll()
		hm.OnPreUpdateEntryRepeat().BindFunc(func(hook_resolver.Resolver) error { return errors.New("pre failed") })
		assert.EqualError(t, h.TriggerUpdateEntryRepeatHooks(ctx, 21, 1, func(*platform.PreUpdateEntryRepeatEvent) error { return nil }), "pre failed")
		hm.OnPreUpdateEntryRepeat().UnbindAll()
		hm.OnPostUpdateEntryRepeat().BindFunc(func(hook_resolver.Resolver) error { return errors.New("post failed") })
		assert.EqualError(t, h.TriggerUpdateEntryRepeatHooks(ctx, 21, 1, func(*platform.PreUpdateEntryRepeatEvent) error { return nil }), "post failed")
		hm.OnPostUpdateEntryRepeat().UnbindAll()
	})

	t.Run("delete entry", func(t *testing.T) {
		var post *platform.PostDeleteEntryEvent
		hm.OnPostDeleteEntry().BindFunc(func(e hook_resolver.Resolver) error {
			post = e.(*platform.PostDeleteEntryEvent)
			return e.Next()
		})
		require.NoError(t, h.TriggerDeleteEntryHooks(ctx, 21, 121, func(ev *platform.PreDeleteEntryEvent) error {
			assert.Equal(t, 21, *ev.MediaID)
			assert.Equal(t, 121, *ev.EntryID)
			return nil
		}))
		assert.Equal(t, 121, *post.EntryID)
		assert.EqualError(t, h.TriggerDeleteEntryHooks(ctx, 21, 121, func(*platform.PreDeleteEntryEvent) error { return errors.New("delete failed") }), "delete failed")
		hm.OnPostDeleteEntry().UnbindAll()

		hm.OnPreDeleteEntry().BindFunc(func(e hook_resolver.Resolver) error { e.PreventDefault(); return e.Next() })
		require.NoError(t, h.TriggerDeleteEntryHooks(ctx, 21, 121, func(*platform.PreDeleteEntryEvent) error { return errors.New("not called") }))
		hm.OnPreDeleteEntry().UnbindAll()
		hm.OnPreDeleteEntry().BindFunc(func(hook_resolver.Resolver) error { return errors.New("pre failed") })
		assert.EqualError(t, h.TriggerDeleteEntryHooks(ctx, 21, 121, func(*platform.PreDeleteEntryEvent) error { return nil }), "pre failed")
		hm.OnPreDeleteEntry().UnbindAll()
		hm.OnPostDeleteEntry().BindFunc(func(hook_resolver.Resolver) error { return errors.New("post failed") })
		assert.EqualError(t, h.TriggerDeleteEntryHooks(ctx, 21, 121, func(*platform.PreDeleteEntryEvent) error { return nil }), "post failed")
		hm.OnPostDeleteEntry().UnbindAll()
	})

	t.Run("reads", func(t *testing.T) {
		hm.OnGetAnime().BindFunc(func(e hook_resolver.Resolver) error {
			e.(*platform.GetAnimeEvent).Anime = &anilist.BaseAnime{ID: 999}
			return e.Next()
		})
		got, err := h.TriggerGetAnimeEvent(&anilist.BaseAnime{ID: 21})
		require.NoError(t, err)
		assert.Equal(t, 999, got.ID, "a hook can replace the answer")

		hm.OnGetAnimeDetails().BindFunc(func(hook_resolver.Resolver) error { return errors.New("details hook") })
		_, err = h.TriggerGetAnimeDetailsEvent(&anilist.AnimeDetailsById_Media{})
		assert.EqualError(t, err, "details hook")
		hm.OnGetManga().BindFunc(func(hook_resolver.Resolver) error { return errors.New("manga hook") })
		_, err = h.TriggerGetMangaEvent(&anilist.BaseManga{})
		assert.EqualError(t, err, "manga hook")
		hm.OnGetStudioDetails().BindFunc(func(hook_resolver.Resolver) error { return errors.New("studio hook") })
		_, err = h.TriggerGetStudioDetailsEvent(&anilist.StudioDetails{})
		assert.EqualError(t, err, "studio hook")
		hm.OnGetAnime().UnbindAll()
		hm.OnGetAnime().BindFunc(func(hook_resolver.Resolver) error { return errors.New("anime hook") })
		_, err = h.TriggerGetAnimeEvent(&anilist.BaseAnime{})
		assert.EqualError(t, err, "anime hook")
		hm.OnGetAnime().UnbindAll()
		hm.OnGetAnimeDetails().UnbindAll()
		hm.OnGetManga().UnbindAll()
		hm.OnGetStudioDetails().UnbindAll()

		details, err := h.TriggerGetAnimeDetailsEvent(&anilist.AnimeDetailsById_Media{SiteURL: new("x")})
		require.NoError(t, err)
		assert.Equal(t, "x", *details.SiteURL)
		manga, err := h.TriggerGetMangaEvent(&anilist.BaseManga{ID: 30})
		require.NoError(t, err)
		assert.Equal(t, 30, manga.ID)
		studio, err := h.TriggerGetStudioDetailsEvent(&anilist.StudioDetails{})
		require.NoError(t, err)
		assert.NotNil(t, studio)
	})
}

// TestCharPlatformHelperCollections locks the list filters and the in-memory media caches.
func TestCharPlatformHelperCollections(t *testing.T) {
	h := newBareHelper()

	animeLists := []*anilist.AnimeCollection_MediaListCollection_Lists{
		{Status: new(anilist.MediaListStatusCurrent)}, {Status: nil}, {Status: new(anilist.MediaListStatusPlanning)},
	}
	assert.Len(t, h.FilterOutCustomAnimeLists(animeLists), 2, "custom lists (no status) are removed")
	assert.Len(t, animeLists, 3, "the input is not changed")
	mangaLists := []*anilist.MangaCollection_MediaListCollection_Lists{{Status: nil}, {Status: new(anilist.MediaListStatusCurrent)}}
	assert.Len(t, h.FilterOutCustomMangaLists(mangaLists), 1)

	manga := &anilist.MangaCollection{MediaListCollection: &anilist.MangaCollection_MediaListCollection{
		Lists: []*anilist.MangaCollection_MediaListCollection_Lists{{Entries: []*anilist.MangaCollection_MediaListCollection_Lists_Entries{
			{Media: &anilist.BaseManga{ID: 1, Format: new(anilist.MediaFormatNovel)}},
			{Media: &anilist.BaseManga{ID: 2, Format: new(anilist.MediaFormatManga)}},
			{Media: &anilist.BaseManga{ID: 3}}, // no format: kept
			{Media: &anilist.BaseManga{ID: 4, Format: new(anilist.MediaFormatOneShot)}},
		}}},
	}}
	h.RemoveNovelsFromMangaCollection(manga)
	ids := []int{}
	for _, e := range manga.MediaListCollection.Lists[0].Entries {
		ids = append(ids, e.Media.ID)
	}
	assert.Equal(t, []int{2, 3, 4}, ids)

	// Media caches: 50 anime, 50 manga, 10 anime with relations (the least recently used
	// goes first); ClearCache empties them.
	for id := 1; id <= 51; id++ {
		h.SetCachedBaseAnime(id, &anilist.BaseAnime{ID: id})
	}
	_, ok := h.GetCachedBaseAnime(1)
	assert.False(t, ok, "the 51st pushed out the first")
	_, ok = h.GetCachedBaseAnime(51)
	assert.True(t, ok)
	for id := 1; id <= 11; id++ {
		h.SetCachedCompleteAnime(id, &anilist.CompleteAnime{ID: id})
	}
	_, ok = h.GetCachedCompleteAnime(1)
	assert.False(t, ok, "the 11th pushed out the first")
	h.SetCachedBaseManga(30, &anilist.BaseManga{ID: 30})
	_, ok = h.GetCachedBaseManga(30)
	assert.True(t, ok)

	h.ClearCache()
	_, ok = h.GetCachedBaseAnime(51)
	assert.False(t, ok)
	_, ok = h.GetCachedCompleteAnime(11)
	assert.False(t, ok)
	_, ok = h.GetCachedBaseManga(30)
	assert.False(t, ok)
}

// TestCharPlatformHelperWithoutCustomSources: without a manager, nothing is a custom source
// and merging does nothing; with a manager over an empty extension bank, an id in the custom
// source range is "custom" but has no extension.
func TestCharPlatformHelperWithoutCustomSources(t *testing.T) {
	ctx := context.Background()
	bare := newBareHelper()
	customID := customsource.GenerateMediaId(3, 7)

	for name, call := range map[string]func() (bool, error){
		"anime":   func() (bool, error) { _, c, err := bare.HandleCustomSourceAnime(ctx, customID); return c, err },
		"details": func() (bool, error) { _, c, err := bare.HandleCustomSourceAnimeDetails(ctx, customID); return c, err },
		"relations": func() (bool, error) {
			_, c, err := bare.HandleCustomSourceAnimeWithRelations(ctx, customID)
			return c, err
		},
		"manga":         func() (bool, error) { _, c, err := bare.HandleCustomSourceManga(ctx, customID); return c, err },
		"manga details": func() (bool, error) { _, c, err := bare.HandleCustomSourceMangaDetails(ctx, customID); return c, err },
		"update": func() (bool, error) {
			return bare.HandleCustomSourceUpdateEntry(ctx, customID, nil, nil, nil, nil, nil)
		},
		"progress": func() (bool, error) { return bare.HandleCustomSourceUpdateEntryProgress(ctx, customID, 1, nil) },
		"repeat":   func() (bool, error) { return bare.HandleCustomSourceUpdateEntryRepeat(ctx, customID, 1) },
		"delete":   func() (bool, error) { return bare.HandleCustomSourceDeleteEntry(ctx, customID, 1) },
	} {
		isCustom, err := call()
		assert.False(t, isCustom, name)
		assert.NoError(t, err, name)
	}
	coll := &anilist.AnimeCollection{MediaListCollection: &anilist.AnimeCollection_MediaListCollection{}}
	bare.MergeCustomSourceAnimeEntries(coll)
	bare.MergeCustomSourceMangaEntries(&anilist.MangaCollection{MediaListCollection: &anilist.MangaCollection_MediaListCollection{}})
	assert.Empty(t, coll.MediaListCollection.Lists)
	assert.Nil(t, bare.GetCustomSourceManager())
	bare.Close()

	env := testutil.NewTestEnv(t)
	h := NewPlatformHelper(util.NewRef[extension.UnifiedBank](extbank.NewStandalone()), env.NewDatabase(""), env.Logger())
	t.Cleanup(h.Close)
	require.NotNil(t, h.GetCustomSourceManager())

	missing := "custom source does not exist or identifier has changed"
	_, isCustom, err := h.HandleCustomSourceAnime(ctx, customID)
	assert.True(t, isCustom)
	assert.EqualError(t, err, missing)
	_, isCustom, err = h.HandleCustomSourceAnimeDetails(ctx, customID)
	assert.True(t, isCustom)
	assert.EqualError(t, err, missing)
	_, isCustom, err = h.HandleCustomSourceAnimeWithRelations(ctx, customID)
	assert.True(t, isCustom)
	assert.EqualError(t, err, missing)
	_, isCustom, err = h.HandleCustomSourceManga(ctx, customID)
	assert.True(t, isCustom)
	assert.EqualError(t, err, missing)
	_, isCustom, err = h.HandleCustomSourceMangaDetails(ctx, customID)
	assert.True(t, isCustom)
	assert.EqualError(t, err, missing)

	// An AniList id is never custom.
	_, isCustom, err = h.HandleCustomSourceAnime(ctx, 21)
	assert.False(t, isCustom)
	assert.NoError(t, err)
	handled, err := h.HandleCustomSourceUpdateEntry(ctx, 21, nil, nil, nil, nil, nil)
	assert.False(t, handled)
	assert.NoError(t, err)

	// A custom id without its extension is handled (no AniList call) and fails.
	handled, err = h.HandleCustomSourceUpdateEntry(ctx, customID, nil, nil, nil, nil, nil)
	assert.True(t, handled)
	assert.EqualError(t, err, "custom source extension not found for media ID")
	handled, err = h.HandleCustomSourceUpdateEntryProgress(ctx, customID, 1, nil)
	assert.True(t, handled)
	assert.Error(t, err)
	handled, err = h.HandleCustomSourceUpdateEntryRepeat(ctx, customID, 1)
	assert.True(t, handled)
	assert.Error(t, err)
	handled, err = h.HandleCustomSourceDeleteEntry(ctx, customID, 1)
	assert.True(t, handled)
	assert.Error(t, err)
}
