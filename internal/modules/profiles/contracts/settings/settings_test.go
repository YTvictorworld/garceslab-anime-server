package settings

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// #101: the viewer settings that were global are per-profile fields, settable by path, with the
// preferred resolutions checked.
func TestViewerSettingsSetPath(t *testing.T) {
	s := &ProfileSettings{}
	for path, value := range map[string]any{
		"library.disableAnimeCardTrailers":    true,
		"library.showTorrentAvailability":     true,
		"torrentstream.autoSelect":            true,
		"torrentstream.preferredResolution":   "720",
		"torrentstream.includeInLibrary":      false,
		"debrid.streamAutoSelect":             true,
		"debrid.streamPreferredResolution":    "1080p",
		"debrid.includeDebridStreamInLibrary": true,
	} {
		require.True(t, IsProfileField(path), path)
		require.NoError(t, s.SetPath(path, value), path)
	}
	assert.True(t, *s.Library.DisableAnimeCardTrailers)
	assert.True(t, *s.Library.ShowTorrentAvailability)
	assert.True(t, *s.Torrentstream.AutoSelect)
	assert.Equal(t, "720", *s.Torrentstream.PreferredResolution)
	assert.False(t, *s.Torrentstream.IncludeInLibrary)
	assert.True(t, *s.Debrid.StreamAutoSelect)
	assert.Equal(t, "1080p", *s.Debrid.StreamPreferredResolution)
	assert.True(t, *s.Debrid.IncludeDebridStreamInLibrary)
	assert.Nil(t, s.Anilist, "only the sections of the paths set are made")
	require.NoError(t, s.Validate())

	assert.ErrorIs(t, s.SetPath("debrid.streamPreferredResolution", "4K"), ErrInvalidSetting)
	assert.ErrorIs(t, s.SetPath("torrentstream.autoSelect", "yes"), ErrInvalidSetting)
	assert.ErrorIs(t, s.SetPath("debrid.provider", "torbox"), ErrInvalidSetting, "the service stays a server setting")
	assert.False(t, IsProfileField("debrid.enabled"))
	assert.False(t, IsProfileField("torrentstream.downloadDir"))
}

func TestViewerSettingsValidateResolutions(t *testing.T) {
	for _, r := range StreamResolutions() {
		s := &ProfileSettings{Debrid: &ProfileDebridOverrides{StreamPreferredResolution: new(r)}, Torrentstream: &ProfileTorrentstreamOverrides{PreferredResolution: new(r)}}
		assert.NoError(t, s.Validate(), r)
	}
	for _, bad := range []string{"4K", "1080i", " 720", "best"} {
		s := &ProfileSettings{Torrentstream: &ProfileTorrentstreamOverrides{PreferredResolution: new(bad)}}
		assert.ErrorIs(t, s.Validate(), ErrInvalidSetting, bad)
		s = &ProfileSettings{Debrid: &ProfileDebridOverrides{StreamPreferredResolution: new(bad)}}
		assert.ErrorIs(t, s.Validate(), ErrInvalidSetting, bad)
	}
}

// WithDefaults fills only what the profile doesn't have, and never shares pointers with the
// defaults.
func TestWithDefaultsKeepsTheProfilesValues(t *testing.T) {
	cur := &ProfileSettings{
		Library: &ProfileLibraryOverrides{DisableAnimeCardTrailers: new(false)},
		Debrid:  &ProfileDebridOverrides{StreamPreferredResolution: new("480")},
	}
	defaults := &ProfileSettings{
		Library:       &ProfileLibraryOverrides{DisableAnimeCardTrailers: new(true), ShowTorrentAvailability: new(true)},
		Anilist:       &ProfileAnilistOverrides{BlurAdultContent: new(true)},
		Torrentstream: &ProfileTorrentstreamOverrides{AutoSelect: new(true)},
		Debrid:        &ProfileDebridOverrides{StreamPreferredResolution: new("1080"), StreamAutoSelect: new(true)},
	}
	got := cur.WithDefaults(defaults)
	assert.False(t, *got.Library.DisableAnimeCardTrailers)
	assert.True(t, *got.Library.ShowTorrentAvailability)
	assert.True(t, *got.Anilist.BlurAdultContent)
	assert.True(t, *got.Torrentstream.AutoSelect)
	assert.Equal(t, "480", *got.Debrid.StreamPreferredResolution)
	assert.True(t, *got.Debrid.StreamAutoSelect)

	*defaults.Debrid.StreamAutoSelect = false
	assert.True(t, *got.Debrid.StreamAutoSelect, "a copy, not the defaults' pointer")
	assert.Nil(t, cur.Anilist, "cur itself isn't changed")
	assert.Equal(t, got, got.WithDefaults(nil))
}
