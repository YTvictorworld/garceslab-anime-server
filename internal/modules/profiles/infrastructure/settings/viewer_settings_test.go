package settings

import (
	"context"
	"fmt"
	"seanime/internal/database/models"
	"sync"
	"testing"

	profiles "seanime/internal/modules/profiles/contracts"
	contractsettings "seanime/internal/modules/profiles/contracts/settings"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// #101: the viewer settings that were global come from the profile when it has them.
func TestEffectiveViewerSettings(t *testing.T) {
	global := &models.Settings{
		BaseModel: models.BaseModel{ID: 1},
		Library:   &models.LibrarySettings{DisableAnimeCardTrailers: false, ShowTorrentAvailability: false, LibraryPath: "/anime"},
		Anilist:   &models.AnilistSettings{},
	}
	p := &ProfileSettings{Library: &ProfileLibraryOverrides{DisableAnimeCardTrailers: new(true), ShowTorrentAvailability: new(true)}}
	got := Effective(global, p)
	assert.True(t, got.Library.DisableAnimeCardTrailers)
	assert.True(t, got.Library.ShowTorrentAvailability)
	assert.Equal(t, "/anime", got.Library.LibraryPath, "the server's own settings stay")
	assert.False(t, global.Library.DisableAnimeCardTrailers, "the global value isn't changed")

	debrid := &models.DebridSettings{Enabled: true, Provider: "torbox", ApiKey: "k", StreamAutoSelect: false, StreamPreferredResolution: "", IncludeDebridStreamInLibrary: false}
	dp := &ProfileSettings{Debrid: &ProfileDebridOverrides{StreamAutoSelect: new(true), StreamPreferredResolution: new("720"), IncludeDebridStreamInLibrary: new(true)}}
	d := EffectiveDebrid(debrid, dp)
	assert.True(t, d.StreamAutoSelect)
	assert.Equal(t, "720", d.StreamPreferredResolution)
	assert.True(t, d.IncludeDebridStreamInLibrary)
	assert.True(t, d.Enabled)
	assert.Equal(t, "torbox", d.Provider)
	assert.False(t, debrid.StreamAutoSelect, "the global value isn't changed")
	assert.Equal(t, *debrid, *EffectiveDebrid(debrid, nil))
	assert.Nil(t, EffectiveDebrid(nil, dp))

	ts := &models.TorrentstreamSettings{Enabled: true, AutoSelect: true, PreferredResolution: "1080", IncludeInLibrary: true, DownloadDir: "/dl"}
	tp := &ProfileSettings{Torrentstream: &ProfileTorrentstreamOverrides{AutoSelect: new(false), PreferredResolution: new("480"), IncludeInLibrary: new(false)}}
	tg := EffectiveTorrentstream(ts, tp)
	assert.False(t, tg.AutoSelect)
	assert.Equal(t, "480", tg.PreferredResolution)
	assert.False(t, tg.IncludeInLibrary)
	assert.Equal(t, "/dl", tg.DownloadDir)
	assert.True(t, ts.AutoSelect)
	partial := EffectiveTorrentstream(ts, &ProfileSettings{Torrentstream: &ProfileTorrentstreamOverrides{PreferredResolution: new("720")}})
	assert.True(t, partial.AutoSelect, "a field the profile doesn't have keeps the server's value")
	assert.Equal(t, "720", partial.PreferredResolution)
}

// Split, SplitDebrid and SplitTorrentstream move the viewer fields of a full body to the profile
// and put the global values back, so a profile never changes the server's defaults.
func TestSplitViewerSettings(t *testing.T) {
	prev := &models.Settings{Library: &models.LibrarySettings{DisableAnimeCardTrailers: false, ShowTorrentAvailability: true}, Anilist: &models.AnilistSettings{}}
	next := &models.Settings{Library: &models.LibrarySettings{DisableAnimeCardTrailers: true, ShowTorrentAvailability: false, LibraryPath: "/new"}, Anilist: &models.AnilistSettings{}}
	got := Split(prev, next, nil)
	assert.True(t, *got.Library.DisableAnimeCardTrailers)
	assert.False(t, *got.Library.ShowTorrentAvailability)
	assert.False(t, next.Library.DisableAnimeCardTrailers, "the global value is put back")
	assert.True(t, next.Library.ShowTorrentAvailability)
	assert.Equal(t, "/new", next.Library.LibraryPath, "the server's own fields are saved")

	dprev := &models.DebridSettings{Provider: "torbox", StreamPreferredResolution: "1080"}
	dnext := &models.DebridSettings{Provider: "realdebrid", StreamAutoSelect: true, StreamPreferredResolution: "480", IncludeDebridStreamInLibrary: true}
	dp := SplitDebrid(dprev, dnext, &ProfileSettings{MarkWatchingOnStart: new(false)})
	assert.True(t, *dp.Debrid.StreamAutoSelect)
	assert.Equal(t, "480", *dp.Debrid.StreamPreferredResolution)
	assert.False(t, *dp.MarkWatchingOnStart, "the profile's other settings stay")
	assert.Equal(t, "1080", dnext.StreamPreferredResolution)
	assert.False(t, dnext.StreamAutoSelect)
	assert.Equal(t, "realdebrid", dnext.Provider)

	tprev := &models.TorrentstreamSettings{IncludeInLibrary: true}
	tnext := &models.TorrentstreamSettings{AutoSelect: true, PreferredResolution: "720", IncludeInLibrary: false, DownloadDir: "/x"}
	tp := SplitTorrentstream(tprev, tnext, nil)
	assert.Equal(t, "720", *tp.Torrentstream.PreferredResolution)
	assert.False(t, *tp.Torrentstream.IncludeInLibrary)
	assert.True(t, tnext.IncludeInLibrary)
	assert.Equal(t, "/x", tnext.DownloadDir)

	assert.False(t, ViewerFieldsChanged(prev, prev))
	assert.True(t, ViewerFieldsChanged(prev, &models.Settings{Library: &models.LibrarySettings{DisableAnimeCardTrailers: true, ShowTorrentAvailability: true}}))
	assert.False(t, ViewerFieldsChanged(prev, &models.Settings{Library: &models.LibrarySettings{ShowTorrentAvailability: true, LibraryPath: "/other"}}), "only the viewer fields count")
	assert.False(t, DebridViewerFieldsChanged(dprev, &models.DebridSettings{Provider: "x", StreamPreferredResolution: "1080"}))
	assert.True(t, DebridViewerFieldsChanged(dprev, &models.DebridSettings{StreamPreferredResolution: "720"}))
	assert.True(t, TorrentstreamViewerFieldsChanged(tprev, &models.TorrentstreamSettings{}))
}

// The server's values of every per-profile field, read from the global settings.
func TestViewerDefaults(t *testing.T) {
	d := ViewerDefaults(
		&models.Settings{Library: &models.LibrarySettings{AutoUpdateProgress: true, DisableAnimeCardTrailers: true, DefaultPlaybackSource: "debridstream"}, Anilist: &models.AnilistSettings{BlurAdultContent: true}},
		&models.DebridSettings{StreamAutoSelect: true, StreamPreferredResolution: "weird", IncludeDebridStreamInLibrary: true},
		&models.TorrentstreamSettings{PreferredResolution: "720", IncludeInLibrary: true},
	)
	assert.True(t, *d.Library.AutoUpdateProgress)
	assert.True(t, *d.Library.DisableAnimeCardTrailers)
	assert.Equal(t, "debridstream", *d.Library.DefaultPlaybackSource)
	assert.True(t, *d.Anilist.BlurAdultContent)
	assert.True(t, *d.Debrid.StreamAutoSelect)
	assert.Equal(t, "", *d.Debrid.StreamPreferredResolution, "an odd global value becomes the highest, never an invalid profile")
	assert.Equal(t, "720", *d.Torrentstream.PreferredResolution)
	require.NoError(t, d.Validate())

	empty := ViewerDefaults(nil, nil, nil)
	assert.Nil(t, empty.Library)
	assert.Nil(t, empty.Debrid)
}

// Without a profile, a body may not change a viewer field (the global values are the server's
// defaults); with one, the fields go to it and the global values stay.
func TestApplyBodiesNeedAProfileToChangeViewerFields(t *testing.T) {
	s, ana, _ := newPlayerTestStore(t)
	ctx := context.Background()

	prev := &models.DebridSettings{StreamPreferredResolution: "1080"}
	same := &models.DebridSettings{Provider: "torbox", StreamPreferredResolution: "1080"}
	require.NoError(t, s.ApplyDebridBody(ctx, 0, prev, same), "the server's own fields may change")
	assert.ErrorIs(t, s.ApplyDebridBody(ctx, 0, prev, &models.DebridSettings{StreamPreferredResolution: "720"}), profiles.ErrProfileRequired)
	assert.ErrorIs(t, s.ApplyTorrentstreamBody(ctx, 0, &models.TorrentstreamSettings{}, &models.TorrentstreamSettings{AutoSelect: true}), profiles.ErrProfileRequired)
	assert.ErrorIs(t, s.ApplySettingsBody(ctx, 0, &models.Settings{Library: &models.LibrarySettings{}}, &models.Settings{Library: &models.LibrarySettings{ShowTorrentAvailability: true}}), profiles.ErrProfileRequired)

	next := &models.DebridSettings{StreamPreferredResolution: "720", StreamAutoSelect: true}
	require.NoError(t, s.ApplyDebridBody(ctx, ana, prev, next))
	assert.Equal(t, "1080", next.StreamPreferredResolution, "the global value is kept")
	got, err := s.Get(ctx, ana)
	require.NoError(t, err)
	assert.Equal(t, "720", *got.Debrid.StreamPreferredResolution)

	assert.ErrorIs(t, s.ApplyDebridBody(ctx, ana, prev, &models.DebridSettings{StreamPreferredResolution: "4K"}), contractsettings.ErrInvalidSetting)
}

// Regression (#101): a settings change and a player preferences change of one profile at the same
// time both rewrite the whole row; before they shared no lock and one of them was lost.
func TestConcurrentSettingsAndPlayerPatchesKeepBoth(t *testing.T) {
	s, ana, _ := newPlayerTestStore(t)
	ctx := context.Background()
	const n = 30
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := s.Update(ctx, ana, func(cur *ProfileSettings) error {
				return cur.SetPath(fmt.Sprintf("library.%s", []string{"autoUpdateProgress", "disableAnimeCardTrailers", "showTorrentAvailability"}[i%3]), true)
			})
			assert.NoError(t, err)
		}()
		go func() {
			defer wg.Done()
			_, err := s.PatchPlayerPrefs(ctx, ana, patchOf(t, fmt.Sprintf(`{"tv":{"subtitleFontSize":%d}}`, 20+i)))
			assert.NoError(t, err)
		}()
	}
	wg.Wait()
	got, err := s.Get(ctx, ana)
	require.NoError(t, err)
	require.NotNil(t, got.Library)
	assert.True(t, *got.Library.AutoUpdateProgress)
	assert.True(t, *got.Library.DisableAnimeCardTrailers)
	assert.True(t, *got.Library.ShowTorrentAvailability)
	prefs, err := s.PlayerPrefs(ctx, ana)
	require.NoError(t, err)
	require.NotNil(t, prefs.TV)
	assert.NotNil(t, prefs.TV.SubtitleFontSize)
}
