package db_test

import (
	"testing"
	"time"

	"seanime/internal/database/models"
	settingssqlite "seanime/internal/modules/settings/infrastructure/sqlite"

	"github.com/stretchr/testify/require"
)

func themeWith(accent string) *models.Theme {
	return &models.Theme{BaseModel: models.BaseModel{ID: 1}, AccentColor: accent}
}

// onceHook returns a hook that runs f the first time it is called only.
func onceHook(f func()) func() {
	done := false
	return func() {
		if done {
			return
		}
		done = true
		f()
	}
}

// #356: GetThemeCopy built its copy from the old theme, a save finished, and the copy was cached
// anyway: every read kept returning the old theme until the next save.
func TestThemeCopyReadDuringSaveDoesNotCacheTheOldTheme(t *testing.T) {
	database := newSettingsTestDatabase(t)
	store := database.AppSettings.(*settingssqlite.Store)
	_, err := database.UpsertTheme(themeWith("#old"))
	require.NoError(t, err)
	// A restart: the next read loads the theme from the database.
	store.ForgetThemeCacheForTests()
	store.OnThemeCopyBuiltForTests(onceHook(func() {
		_, err := database.UpsertTheme(themeWith("#new"))
		require.NoError(t, err)
	}))
	t.Cleanup(func() { store.OnThemeCopyBuiltForTests(nil) })

	// The copy is built while the save runs; either theme may be returned to that caller.
	_, err = database.GetThemeCopy()
	require.NoError(t, err)

	got, err := database.GetThemeCopy()
	require.NoError(t, err)
	require.Equal(t, "#new", got.AccentColor, "the copy cached after the save must be the saved theme")
	theme, err := database.GetTheme()
	require.NoError(t, err)
	require.Equal(t, "#new", theme.AccentColor)
}

// #356: the same for GetTheme itself: it read the old theme from the database, a save finished
// and cached the new one, then the read stored the old one over it.
func TestThemeReadDuringSaveDoesNotCacheTheOldTheme(t *testing.T) {
	database := newSettingsTestDatabase(t)
	store := database.AppSettings.(*settingssqlite.Store)
	_, err := database.UpsertTheme(themeWith("#old"))
	require.NoError(t, err)
	store.ForgetThemeCacheForTests()
	store.OnThemeReadForTests(onceHook(func() {
		_, err := database.UpsertTheme(themeWith("#new"))
		require.NoError(t, err)
	}))
	t.Cleanup(func() { store.OnThemeReadForTests(nil) })

	_, err = database.GetTheme()
	require.NoError(t, err)

	got, err := database.GetTheme()
	require.NoError(t, err)
	require.Equal(t, "#new", got.AccentColor)
}

// #356: GetCachedMediaFillers handed out the cached map and items themselves: a caller changing
// them changed what every other caller reads (and raced with them).
func TestMediaFillersAreCopiesNobodySharesWithTheCache(t *testing.T) {
	database := newSettingsTestDatabase(t)
	require.NoError(t, database.InsertMediaFiller("animefillerlist", 1, "one", time.Unix(0, 0), []string{"3", "4"}))

	first, err := database.GetCachedMediaFillers()
	require.NoError(t, err)
	first[1].FillerEpisodes[0] = "changed"
	first[1].FillerEpisodes = append(first[1].FillerEpisodes, "9")
	first[1].Slug = "changed"
	delete(first, 1)

	again, err := database.GetCachedMediaFillers()
	require.NoError(t, err)
	require.Equal(t, []string{"3", "4"}, again[1].FillerEpisodes)
	require.Equal(t, "one", again[1].Slug)

	item, ok := database.GetMediaFillerItem(1)
	require.True(t, ok)
	item.FillerEpisodes[1] = "changed"
	item.MediaId = 99
	item2, ok := database.GetMediaFillerItem(1)
	require.True(t, ok)
	require.Equal(t, []string{"3", "4"}, item2.FillerEpisodes)
	require.Equal(t, 1, item2.MediaId)
}

// Review of #357: two theme saves in flight wrote the database in one order and the cache in the
// other, so the cache held a theme that was not the last one saved. The first save is held after
// it wrote the database; the second one saves meanwhile.
func TestConcurrentThemeSavesLeaveTheCacheEqualToTheDatabase(t *testing.T) {
	database := newSettingsTestDatabase(t)
	store := database.AppSettings.(*settingssqlite.Store)
	paused, release := pauseFirstSaveAfterMerge(t, store.OnThemeSavedForTests)

	first := themeWith("#first")
	runConcurrently(t, paused, release,
		func() { _, _ = database.UpsertTheme(first) },
		func() { _, _ = database.UpsertTheme(themeWith("#second")) })

	cached, err := database.GetTheme()
	require.NoError(t, err)
	cachedAccent := cached.AccentColor
	store.ForgetThemeCacheForTests()
	stored, err := database.GetTheme()
	require.NoError(t, err)
	require.Equal(t, stored.AccentColor, cachedAccent, "the cache must hold what the database holds")
}

// Review of #357: the cache held the caller's own theme, so a caller changing it changed the cache.
func TestThemeCacheKeepsItsOwnCopyOfASavedTheme(t *testing.T) {
	database := newSettingsTestDatabase(t)
	saved := themeWith("#saved")
	saved.HomeItems = []byte("abc")
	_, err := database.UpsertTheme(saved)
	require.NoError(t, err)
	saved.AccentColor = "#changed"
	saved.HomeItems[0] = 'x'

	got, err := database.GetTheme()
	require.NoError(t, err)
	require.Equal(t, "#saved", got.AccentColor)
	require.Equal(t, []byte("abc"), got.HomeItems)
}
