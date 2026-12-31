package webapi

import (
	"context"
	"testing"

	"seanime/internal/database/models"
	profiles "seanime/internal/modules/profiles/contracts"

	"github.com/stretchr/testify/assert"
)

// viewerSettingsApp is a WebApp whose settings follow the profile in ctx, as core.App's do: Ana
// (5) shows debrid streams and the availability, the server doesn't.
type viewerSettingsApp struct {
	WebApp
}

func (viewerSettingsApp) Settings() *models.Settings {
	return &models.Settings{Library: &models.LibrarySettings{ShowTorrentAvailability: false}}
}
func (viewerSettingsApp) TorrentstreamSettings() *models.TorrentstreamSettings {
	return &models.TorrentstreamSettings{Enabled: true, IncludeInLibrary: true}
}
func (viewerSettingsApp) DebridSettings() *models.DebridSettings {
	return &models.DebridSettings{Enabled: true, IncludeDebridStreamInLibrary: false}
}
func (viewerSettingsApp) EffectiveSettings(ctx context.Context, g *models.Settings) *models.Settings {
	if profiles.IDFromContext(ctx) == 5 {
		c := *g.Library
		c.ShowTorrentAvailability = true
		return &models.Settings{Library: &c}
	}
	return g
}
func (viewerSettingsApp) EffectiveDebrid(ctx context.Context, g *models.DebridSettings) *models.DebridSettings {
	c := *g
	if profiles.IDFromContext(ctx) == 5 {
		c.IncludeDebridStreamInLibrary = true
	}
	return &c
}
func (viewerSettingsApp) EffectiveTorrentstream(ctx context.Context, g *models.TorrentstreamSettings) *models.TorrentstreamSettings {
	c := *g
	if profiles.IDFromContext(ctx) == 5 {
		c.IncludeInLibrary = false
	}
	return &c
}

// #101: the library collection shows the streaming entries and the availability by the profile's
// own "include in library" and "show availability".
func TestLibraryStreamsFollowTheProfile(t *testing.T) {
	h := &WebHandler{App: viewerSettingsApp{}}
	ana := profiles.WithProfile(context.Background(), &profiles.Profile{ID: 5})
	assert.Equal(t, libraryStreams{torrent: false, debrid: true, availability: true}, h.streamingInLibrary(ana))
	assert.Equal(t, libraryStreams{torrent: true, debrid: false, availability: false}, h.streamingInLibrary(context.Background()),
		"another profile, or none: the server's values")
}
