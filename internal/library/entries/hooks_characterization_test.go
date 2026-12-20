package anime_test

// Characterization of the plugin hooks the anime library entries trigger (S-18b (d), #51): which
// hooks run, in which order and with which events, so that passing the hook manager in instead
// of reading the global one can't change them unnoticed. Golden file:
// testdata/hooks_characterization.golden (rewrite with UPDATE_HOOK_GOLDEN=1, on purpose).

import (
	"fmt"
	"seanime/internal/catalog/metadata_provider"
	anime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	extbank "seanime/internal/modules/extensions/application/bank"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/modules/extensions/contracts/hook/hooktest"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"seanime/internal/testutil"
	"seanime/internal/util"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// useHookRecorder gives the code under test a fresh hook manager with a recorder on every hook.
func useHookRecorder(t *testing.T) (hook.Manager, *hooktest.Recorder) {
	t.Helper()
	hm := hook.NewHookManager(hook.NewHookManagerOptions{Logger: util.NewLogger()})
	return hm, hooktest.Record(hm)
}

// The episode metadata hooks run once per episode, from several goroutines at once.
var episodeMetadataHooks = []string{"OnAnimeEpisodeMetadataRequested", "OnAnimeEpisodeMetadata"}

func TestCharEntriesHooks(t *testing.T) {
	hm, rec := useHookRecorder(t)
	var out strings.Builder
	section := func(name string) {
		fmt.Fprintf(&out, "== %s\n%s", name, rec.Text(episodeMetadataHooks...))
		rec.Reset()
	}

	mp := newCharMetadataProvider(t)
	env := testutil.NewTestEnv(t)
	mp.Provider = metadata_provider.NewTestProviderWithHooks(env, env.MustNewDatabase(env.Logger()), extbank.NewStandalone(), hm)
	show := charMedia(9801, "Hook Show", withEpisodes(3))
	fetched := charMedia(9802, "Hook Fetched", withEpisodes(2))
	mp.set(show.ID, charMetadata(show, 3))
	mp.set(fetched.ID, charMetadata(fetched, 2))
	collection := charCollection(charEntry{media: show, status: anilist.MediaListStatusCurrent, progress: 1})
	files := charMainFiles(show.ID, "Hook Show", 1, 2)
	plat := newCharPlatform(fetched)

	_, err := anime.NewEntry(t.Context(), &anime.NewEntryOptions{
		HookManager: hm,
		MediaId:     show.ID, LocalFiles: files, AnimeCollection: collection,
		PlatformRef: plat.ref(), MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	section("NewEntry, in the collection")

	_, err = anime.NewEntry(t.Context(), &anime.NewEntryOptions{
		HookManager: hm,
		MediaId:     fetched.ID, AnimeCollection: collection,
		PlatformRef: plat.ref(), MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	section("NewEntry, fetched from the platform")

	// A plugin that answers the request itself: the entry it sets is returned.
	id := hm.OnAnimeEntryRequested().BindFunc(func(e hook_resolver.Resolver) error {
		ev := e.(*anime.AnimeEntryRequestedEvent)
		ev.Entry = &anime.Entry{MediaId: ev.MediaId}
		ev.PreventDefault()
		return e.Next()
	})
	entry, err := anime.NewEntry(t.Context(), &anime.NewEntryOptions{
		HookManager: hm,
		MediaId:     show.ID, LocalFiles: files, AnimeCollection: collection,
		PlatformRef: plat.ref(), MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	require.Equal(t, show.ID, entry.MediaId)
	hm.OnAnimeEntryRequested().Unbind(id)
	section("NewEntry, request answered by a handler (default prevented)")

	_, err = anime.NewLibraryCollection(t.Context(), &anime.NewLibraryCollectionOptions{
		HookManager:     hm,
		AnimeCollection: collection, LocalFiles: files,
		PlatformRef: plat.ref(), MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	section("NewLibraryCollection")

	behind := charMedia(9803, "Hook Behind", withEpisodes(3))
	mp.set(behind.ID, charMetadata(behind, 3))
	_ = anime.NewMissingEpisodes(&anime.NewMissingEpisodesOptions{
		HookManager:         hm,
		AnimeCollection:     charCollection(charEntry{media: behind, status: anilist.MediaListStatusCurrent, progress: 1}),
		LocalFiles:          charMainFiles(behind.ID, "Hook Behind", 1),
		MetadataProviderRef: mp.ref(),
	})
	section("NewMissingEpisodes")

	soon := charMedia(9804, "Hook Soon", withStatus(anilist.MediaStatusReleasing), withNextAiring(2, 1_700_000_100, 100))
	mp.set(soon.ID, charMetadata(soon, 2))
	_ = anime.NewUpcomingEpisodes(&anime.NewUpcomingEpisodesOptions{
		HookManager:         hm,
		AnimeCollection:     charCollection(charEntry{media: soon, status: anilist.MediaListStatusCurrent}),
		MetadataProviderRef: mp.ref(),
	})
	section("NewUpcomingEpisodes")

	anime.ClearEpisodeCollectionCache() // a collection built before (another -count run) skips the hooks
	ecMedia := charMedia(9805, "Hook Episodes", withEpisodes(2))
	mp.set(ecMedia.ID, charMetadata(ecMedia, 2))
	_, err = anime.NewEpisodeCollection(anime.NewEpisodeCollectionOptions{
		HookManager: hm,
		Media:       ecMedia, MetadataProviderRef: mp.ref(),
	})
	require.NoError(t, err)
	section("NewEpisodeCollection")

	_, ok := anime.NewEntryLibraryData(&anime.NewEntryLibraryDataOptions{
		HookManager:     hm,
		EntryLocalFiles: files, MediaId: show.ID, CurrentProgress: 1,
	})
	require.True(t, ok)
	section("NewEntryLibraryData")

	hooktest.AssertGolden(t, "testdata/hooks_characterization.golden", out.String())
}
