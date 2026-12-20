package core

import (
	"seanime/internal/database/models"
	"sync/atomic"
)

// The settings in use. InitOrRefreshModules (and the other InitOrRefresh… methods) replace them
// when settings are saved, while requests and background jobs read them, so each one is an
// atomic pointer (#318). A reader takes the value once and uses that copy; the value itself is
// never changed in place.

// secondarySettingsRefs holds the transcoding, torrent streaming and debrid settings in use.
type secondarySettingsRefs struct {
	mediastream   atomic.Pointer[models.MediastreamSettings]
	torrentstream atomic.Pointer[models.TorrentstreamSettings]
	debrid        atomic.Pointer[models.DebridSettings]
	dummyDebrid   atomic.Pointer[models.DummyDebridSettings]
}

// SecondarySettings is a snapshot of the transcoding, torrent streaming and debrid settings in
// use (each nil until it is first loaded).
type SecondarySettings struct {
	Mediastream   *models.MediastreamSettings
	Torrentstream *models.TorrentstreamSettings
	Debrid        *models.DebridSettings
	DummyDebrid   *models.DummyDebridSettings
}

// Settings returns the app settings in use (nil until the first InitOrRefreshModules with saved
// settings).
func (a *App) Settings() *models.Settings {
	return a.settings.Load()
}

// SetSettings replaces the app settings in use.
func (a *App) SetSettings(s *models.Settings) {
	a.settings.Store(s)
}

// SecondarySettings returns a snapshot of the transcoding, torrent streaming and debrid settings
// in use.
func (a *App) SecondarySettings() SecondarySettings {
	return SecondarySettings{
		Mediastream:   a.secondarySettings.mediastream.Load(),
		Torrentstream: a.secondarySettings.torrentstream.Load(),
		Debrid:        a.secondarySettings.debrid.Load(),
		DummyDebrid:   a.secondarySettings.dummyDebrid.Load(),
	}
}

// SetDummyDebridSettings replaces the dummy debrid settings in use.
func (a *App) SetDummyDebridSettings(s *models.DummyDebridSettings) {
	a.secondarySettings.dummyDebrid.Store(s)
}

// SetDebridSettings replaces the debrid settings in use, without refreshing the debrid client
// (InitOrRefreshDebridSettings does both).
func (a *App) SetDebridSettings(s *models.DebridSettings) {
	a.secondarySettings.debrid.Store(s)
}

// LibraryDir returns the library folder in use ("" until the first InitOrRefreshModules with
// library settings).
func (a *App) LibraryDir() string {
	if dir := a.libraryDir.Load(); dir != nil {
		return *dir
	}
	return ""
}
