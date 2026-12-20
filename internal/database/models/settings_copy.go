package models

import "seanime/internal/util"

// The copies of the app settings that the settings store and the routes make (they were in
// internal/database/db until refactor step S-19 (c) moved the settings table to the settings
// module; they hold no storage code).

// DetachSharedSections returns s with its own copy of every section it shares with the cached
// settings (and s itself copied if it is the cached value), so a save never writes into a value
// other goroutines are reading. Sections s owns are left as they are: the cache keeps holding the
// caller's own value.
func DetachSharedSections(s, cached *Settings) *Settings {
	if s == nil || cached == nil {
		return s
	}
	if s == cached {
		cp := *s
		s = &cp
	}
	if s.Library != nil && (s.Library == cached.Library || sharesSlice(s.Library.LibraryPaths, cached.GetLibrary().LibraryPaths)) {
		lib := *s.Library
		if lib.LibraryPaths != nil {
			lib.LibraryPaths = append(LibraryPaths{}, lib.LibraryPaths...)
		}
		s.Library = &lib
	}
	if s.Torrent != nil && s.Torrent == cached.Torrent {
		s.Torrent = new(*s.Torrent)
	}
	if s.Manga != nil && s.Manga == cached.Manga {
		s.Manga = new(*s.Manga)
	}
	if s.MediaPlayer != nil && s.MediaPlayer == cached.MediaPlayer {
		s.MediaPlayer = new(*s.MediaPlayer)
	}
	if s.Nakama != nil && s.Nakama == cached.Nakama {
		nakama := *s.Nakama
		if nakama.HostUnsharedAnimeIds != nil {
			nakama.HostUnsharedAnimeIds = append(IntSlice{}, nakama.HostUnsharedAnimeIds...)
		}
		s.Nakama = &nakama
	}
	return s
}

// sharesSlice is true when a and b use the same backing array.
func sharesSlice(a, b []string) bool {
	return len(a) > 0 && len(b) > 0 && &a[0] == &b[0]
}

// GetSettings returns the app settings: a copy of the cached value, the caller's to change
// (#331). It used to return the cached value itself, which core.App keeps as the settings in use
// and every other reader holds, so a caller that changed it changed it for everyone while they
// read it.

func CopySettings(s *Settings) *Settings {
	if s == nil {
		return nil
	}
	cp := *s
	if s.Library != nil {
		lib := *s.Library
		if lib.LibraryPaths != nil {
			lib.LibraryPaths = append(LibraryPaths{}, lib.LibraryPaths...)
		}
		cp.Library = &lib
	}
	if s.MediaPlayer != nil {
		cp.MediaPlayer = new(*s.MediaPlayer)
	}
	if s.Torrent != nil {
		cp.Torrent = new(*s.Torrent)
	}
	if s.Manga != nil {
		cp.Manga = new(*s.Manga)
	}
	if s.Anilist != nil {
		cp.Anilist = new(*s.Anilist)
	}
	if s.ListSync != nil {
		cp.ListSync = new(*s.ListSync)
	}
	if s.AutoDownloader != nil {
		cp.AutoDownloader = new(*s.AutoDownloader)
	}
	if s.Discord != nil {
		cp.Discord = new(*s.Discord)
	}
	if s.Notifications != nil {
		cp.Notifications = new(*s.Notifications)
	}
	if s.Nakama != nil {
		nakama := *s.Nakama
		if nakama.HostUnsharedAnimeIds != nil {
			nakama.HostUnsharedAnimeIds = append(IntSlice{}, nakama.HostUnsharedAnimeIds...)
		}
		cp.Nakama = &nakama
	}
	return &cp
}

func ResolveSettingsPathsPhysical(settings *Settings) {
	if settings == nil {
		return
	}
	if settings.Library != nil {
		settings.Library.LibraryPath = util.ResolvePhysicalPath(settings.Library.LibraryPath)
		for i, p := range settings.Library.LibraryPaths {
			settings.Library.LibraryPaths[i] = util.ResolvePhysicalPath(p)
		}
	}
	if settings.Manga != nil {
		settings.Manga.LocalSourceDirectory = util.ResolvePhysicalPath(settings.Manga.LocalSourceDirectory)
	}
}

func VirtualizeSettingsPaths(settings *Settings) {
	if !util.IsIOS() || settings == nil {
		return
	}
	if settings.Library != nil {
		settings.Library.LibraryPath = util.ResolveVirtualPath(settings.Library.LibraryPath)
		for i, p := range settings.Library.LibraryPaths {
			settings.Library.LibraryPaths[i] = util.ResolveVirtualPath(p)
		}
	}
	if settings.Manga != nil {
		settings.Manga.LocalSourceDirectory = util.ResolveVirtualPath(settings.Manga.LocalSourceDirectory)
	}
}

// CloneSettings is CopySettings (a copy that shares nothing with settings) with a nil
// LibraryPaths turned into an empty list: what the database row and the client's settings get,
// where the list is always present. GetSettings and the cache use CopySettings, which keeps nil
// as nil so a reader sees exactly what was saved.
func CloneSettings(settings *Settings) *Settings {
	clone := CopySettings(settings)
	if clone != nil && clone.Library != nil && clone.Library.LibraryPaths == nil {
		clone.Library.LibraryPaths = LibraryPaths{}
	}
	return clone
}
