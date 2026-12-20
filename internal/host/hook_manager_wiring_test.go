package host

import (
	"seanime/internal/core"
	"seanime/internal/hook"
	"seanime/internal/hook/hooktest"
	libraryanime "seanime/internal/library/entries"
	"seanime/internal/modules/catalog/contracts/anilist"
	"testing"

	"github.com/stretchr/testify/require"
)

// Verifies the hook manager's wiring (refactor step S-18b (d)): the extensions module creates it,
// core keeps that one and passes it on (the legacy pieces core builds trigger their hooks on it),
// and the server no longer sets the deprecated global.
func TestHookManagerIsTheExtensionsModules(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := core.NewApp(appConfigOptions(core.SeanimeFlags{DataDir: dataDir}, nil), nil)
	t.Cleanup(app.Cleanup)

	m := extensionsModuleOf(app)
	require.NotNil(t, m)
	require.NotNil(t, m.HookManager())
	require.True(t, m.HookManager() == app.HookManager, "core must keep the module's hook manager")
	require.True(t, app.ExtensionsParts().HookManager == app.HookManager)
	require.False(t, hook.LegacyGlobal() == app.HookManager, "the server must not set the deprecated global")

	// Pieces core builds trigger their hooks on the app's manager.
	rec := hooktest.Record(app.HookManager)
	title := "Wiring Show"
	media := &anilist.BaseAnime{ID: 424201, Title: &anilist.BaseAnime_Title{English: &title}}
	app.FillerManager.HydrateEpisodeFillerData(media.ID, []*libraryanime.Episode{{EpisodeNumber: 1, EpisodeMetadata: &libraryanime.EpisodeMetadata{}}})
	app.MetadataProviderRef.Get().GetAnimeMetadataWrapper(media, nil).GetEpisodeMetadata("1")
	require.Equal(t, []string{
		"OnHydrateEpisodeFillerDataRequested",
		"OnAnimeEpisodeMetadataRequested", // without metadata, the wrapper stops after the request
	}, rec.Names())
}
