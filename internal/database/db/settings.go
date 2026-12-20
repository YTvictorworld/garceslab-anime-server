package db

import (
	"seanime/internal/database/models"
	sharedsettings "seanime/internal/shared/settings"
	"seanime/internal/util"
	"strings"
	"sync/atomic"

	"gorm.io/gorm/clause"
)

// The app settings are cached in the Database's settings store (internal/shared/settings), which
// internal/host creates and passes in (refactor step S-07). It used to be the package variable
// CurrSettings, read and written without a lock.

// currSettingsStore is the store CurrSettings reads: the one internal/host gave the app's
// database (UseSettingsStoreForCurrSettings).
var currSettingsStore atomic.Pointer[sharedsettings.Store[models.Settings]]

// CurrSettings returns the app settings cached by the server's database, or nil before they are
// read for the first time (or outside the server, as in tests).
//
// Deprecated: a bridge for code that reads the settings without a *Database (refactor step S-07,
// removed in S-19). Use Database.GetSettings, or get the settings store passed in.
func CurrSettings() *models.Settings {
	if store := currSettingsStore.Load(); store != nil {
		return store.Get()
	}
	return nil
}

// UseSettingsStoreForCurrSettings makes CurrSettings read store. internal/host calls it once at
// startup with the store of the app's database.
func UseSettingsStoreForCurrSettings(store *sharedsettings.Store[models.Settings]) {
	currSettingsStore.Store(store)
}

// SettingsStore is the store that caches the app settings of this database.
func (db *Database) SettingsStore() *sharedsettings.Store[models.Settings] {
	return db.settings
}

// UpsertSettings saves the app settings and caches them. Clients and plugins never get the
// settings' passwords and API keys (#288), so they save them back empty: an empty secret keeps the
// stored one, a new one replaces it and a Clear... flag removes it (models.Settings.KeepStoredSecrets),
// for every caller.
func (db *Database) UpsertSettings(settings *models.Settings) (*models.Settings, error) {
	db.settingsSaveMu.Lock()
	defer db.settingsSaveMu.Unlock()
	return db.upsertSettingsLocked(settings)
}

// upsertSettingsLocked is UpsertSettings for a caller that holds settingsSaveMu.
func (db *Database) upsertSettingsLocked(settings *models.Settings) (*models.Settings, error) {
	if settings != nil {
		// Without the stored settings, a save with empty secrets (what every client sends) would
		// wipe them: fail instead.
		prev, err := db.GetSettings()
		if err != nil {
			db.Logger.Error().Err(err).Msg("db: Failed to read the settings before saving them")
			return nil, err
		}
		// The callers often save a shallow copy of the cached settings (the auto-downloader and
		// media-player routes, UpsertNakamaSettings): its sections are the ones every reader
		// holds. Everything below writes into the sections, so they get their own copy first.
		settings = detachSharedSections(settings, prev)
		settings.KeepStoredSecrets(prev)
		if testHookSettingsMerged != nil {
			testHookSettingsMerged()
		}
	}
	if settings != nil && settings.Torrent != nil {
		settings.Torrent.QBittorrentHost = strings.TrimSpace(strings.Trim(settings.Torrent.QBittorrentHost, "\""))
		settings.Torrent.TransmissionHost = strings.TrimSpace(strings.Trim(settings.Torrent.TransmissionHost, "\""))
		settings.Torrent.QBittorrentPath = strings.TrimSpace(strings.Trim(settings.Torrent.QBittorrentPath, "\""))
		settings.Torrent.TransmissionPath = strings.TrimSpace(strings.Trim(settings.Torrent.TransmissionPath, "\""))
	}
	dbSettings := CloneSettings(settings)
	VirtualizeSettingsPaths(dbSettings)

	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(dbSettings).Error

	if err != nil {
		db.Logger.Error().Err(err).Msg("db: Failed to save settings in the database")
		return nil, err
	}

	keepSavedColumnDefaults(settings, dbSettings)
	ResolveSettingsPathsPhysical(settings)
	// The cache gets its own copy: the caller keeps settings and may change it later (#331).
	db.settings.Set(copySettings(settings))

	db.Logger.Debug().Msg("db: Settings saved")
	return settings, nil
}

// keepSavedColumnDefaults gives settings the column defaults gorm filled in saved (the row it
// wrote): a zero field whose column has a default (Discord's RichPresenceUseMediaTitleStatus) is
// saved with the default and set to it in saved. Before #331 the row shared these sections with
// the caller's value, so the caller and the cache saw the default too; they still do. Library and
// Manga are left out: saved holds their paths in the database's form, and no column of theirs has a
// default. saved is the save's own copy, so settings doesn't share the sections with anything.
func keepSavedColumnDefaults(settings, saved *models.Settings) {
	settings.MediaPlayer = saved.MediaPlayer
	settings.Torrent = saved.Torrent
	settings.Anilist = saved.Anilist
	settings.ListSync = saved.ListSync
	settings.AutoDownloader = saved.AutoDownloader
	settings.Discord = saved.Discord
	settings.Notifications = saved.Notifications
	settings.Nakama = saved.Nakama
}

// Test hooks: called by a save right after it merged the stored secrets into what it saves.
var (
	testHookSettingsMerged func()
	testHookDebridMerged   func()
)

// detachSharedSections returns s with its own copy of every section it shares with the cached
// settings (and s itself copied if it is the cached value), so a save never writes into a value
// other goroutines are reading. Sections s owns are left as they are: the cache keeps holding the
// caller's own value.
func detachSharedSections(s, cached *models.Settings) *models.Settings {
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
			lib.LibraryPaths = append(models.LibraryPaths{}, lib.LibraryPaths...)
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
			nakama.HostUnsharedAnimeIds = append(models.IntSlice{}, nakama.HostUnsharedAnimeIds...)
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
func (db *Database) GetSettings() (*models.Settings, error) {

	if cached := db.settings.Get(); cached != nil {
		return copySettings(cached), nil
	}

	var settings models.Settings
	err := db.gormdb.Where("id = ?", 1).Find(&settings).Error

	if err != nil {
		return nil, err
	}

	ResolveSettingsPathsPhysical(&settings)

	db.settings.Set(&settings)
	return copySettings(&settings), nil
}

// copySettings returns a copy of s that shares nothing with it: every section and slice is
// copied, and nil ones stay nil.
func copySettings(s *models.Settings) *models.Settings {
	if s == nil {
		return nil
	}
	cp := *s
	if s.Library != nil {
		lib := *s.Library
		if lib.LibraryPaths != nil {
			lib.LibraryPaths = append(models.LibraryPaths{}, lib.LibraryPaths...)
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
			nakama.HostUnsharedAnimeIds = append(models.IntSlice{}, nakama.HostUnsharedAnimeIds...)
		}
		cp.Nakama = &nakama
	}
	return &cp
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (db *Database) GetLibraryPathFromSettings() (string, error) {
	settings, err := db.GetSettings()
	if err != nil {
		return "", err
	}
	return util.ResolvePhysicalPath(settings.Library.LibraryPath), nil
}

func (db *Database) GetAdditionalLibraryPathsFromSettings() ([]string, error) {
	settings, err := db.GetSettings()
	if err != nil {
		return []string{}, err
	}
	resolved := make([]string, len(settings.Library.LibraryPaths))
	for i, p := range settings.Library.LibraryPaths {
		resolved[i] = util.ResolvePhysicalPath(p)
	}
	return resolved, nil
}

func (db *Database) GetAllLibraryPathsFromSettings() ([]string, error) {
	settings, err := db.GetSettings()
	if err != nil {
		return []string{}, err
	}
	if settings.Library == nil {
		return []string{}, nil
	}
	r := append([]string{settings.Library.LibraryPath}, settings.Library.LibraryPaths...)
	resolved := make([]string, len(r))
	for i, p := range r {
		resolved[i] = util.ResolvePhysicalPath(p)
	}
	return resolved, nil
}

func (db *Database) AllLibraryPathsFromSettings(settings *models.Settings) *[]string {
	if settings.Library == nil {
		return &[]string{}
	}
	r := append([]string{settings.Library.LibraryPath}, settings.Library.LibraryPaths...)
	resolved := make([]string, len(r))
	for i, p := range r {
		resolved[i] = util.ResolvePhysicalPath(p)
	}
	return &resolved
}

func (db *Database) AutoUpdateProgressIsEnabled() (bool, error) {
	settings, err := db.GetSettings()
	if err != nil {
		return false, err
	}
	// No library section yet (before the first setup): the switch is off (#218).
	if settings.Library == nil {
		return false, nil
	}
	return settings.Library.AutoUpdateProgress, nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// The transcoding (mediastream) settings are cached in the Database's store
// (internal/shared/settings), which internal/host creates and passes in (refactor step S-15 (d);
// it was the package variable CurrMediastreamSettings, under a lock since #205). The torrent
// streaming settings are cached in a store of their own that each Database creates (#304): they
// were the package variable CurrTorrentstreamSettings, shared by every Database in the process,
// which tests reset between runs while a save from the previous test could still be using it. A
// cached value is shared by every reader: never change it, build a changed copy and save it
// (Upsert) or swap it in (ReplaceCached...).

// MediastreamSettingsStore is the store that caches the transcoding settings of this database.
func (db *Database) MediastreamSettingsStore() *sharedsettings.Store[models.MediastreamSettings] {
	return db.mediastreamSettings
}

func (db *Database) UpsertMediastreamSettings(settings *models.MediastreamSettings) (*models.MediastreamSettings, error) {

	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(settings).Error

	if err != nil {
		db.Logger.Error().Err(err).Msg("db: Failed to save media streaming settings in the database")
		return nil, err
	}

	db.mediastreamSettings.Set(settings)

	db.Logger.Debug().Msg("db: Media streaming settings saved")
	return settings, nil

}

func (db *Database) GetMediastreamSettings() (*models.MediastreamSettings, bool) {

	if cached := db.mediastreamSettings.Get(); cached != nil {
		return cached, true
	}

	var settings models.MediastreamSettings
	err := db.gormdb.Where("id = ?", 1).First(&settings).Error

	if err != nil {
		return nil, false
	}
	return &settings, true
}

// ReplaceCachedMediastreamSettings caches next instead of prev, without saving it, if the cache
// still holds prev (a value GetMediastreamSettings returned); otherwise it does nothing. The
// mediastream module uses it to cache the settings with its default executable paths filled in, as
// it did before by changing the cached value in place (#205).
func (db *Database) ReplaceCachedMediastreamSettings(prev, next *models.MediastreamSettings) {
	if prev != nil {
		db.mediastreamSettings.CompareAndSwap(prev, next)
	}
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (db *Database) UpsertTorrentstreamSettings(settings *models.TorrentstreamSettings) (*models.TorrentstreamSettings, error) {

	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(settings).Error

	if err != nil {
		db.Logger.Error().Err(err).Msg("db: Failed to save torrent streaming settings in the database")
		return nil, err
	}

	db.torrentstreamSettings.Set(settings)

	db.Logger.Debug().Msg("db: Torrent streaming settings saved")
	return settings, nil
}

func (db *Database) GetTorrentstreamSettings() (*models.TorrentstreamSettings, bool) {

	if cached := db.torrentstreamSettings.Get(); cached != nil {
		return cached, true
	}

	var settings models.TorrentstreamSettings
	err := db.gormdb.Where("id = ?", 1).First(&settings).Error

	if err != nil {
		return nil, false
	}
	return &settings, true
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// The debrid settings and the dummy debrid settings are cached in the Database's stores
// (internal/shared/settings), which internal/host creates and passes in (refactor step S-13).
// They used to be the package variables CurrentDebridSettings and CurrentDummyDebridSettings,
// read and written without a lock (#201). The caching rules didn't change: Upsert caches the
// caller's value; GetDebridSettings never caches what it reads, GetDummyDebridSettings caches its
// first read.

// DebridSettingsStore is the store that caches the debrid settings of this database.
func (db *Database) DebridSettingsStore() *sharedsettings.Store[models.DebridSettings] {
	return db.debridSettings
}

// DummyDebridSettingsStore is the store that caches the dummy debrid settings of this database.
func (db *Database) DummyDebridSettingsStore() *sharedsettings.Store[models.DummyDebridSettings] {
	return db.dummyDebridSettings
}

// SaveDebridSettingsKeepingKey saves debrid settings a client or a plugin sent, which never hold
// the stored API key (#277): an empty key keeps the stored one, a new one replaces it and
// ClearApiKey removes it (models.DebridSettings.KeepStoredApiKey).
// The read, the merge and the write happen under one lock, so two saves never interleave.
func (db *Database) SaveDebridSettingsKeepingKey(settings *models.DebridSettings) (*models.DebridSettings, error) {
	db.debridSaveMu.Lock()
	defer db.debridSaveMu.Unlock()
	prev, _ := db.GetDebridSettings()
	settings.KeepStoredApiKey(prev)
	if testHookDebridMerged != nil {
		testHookDebridMerged()
	}
	return db.upsertDebridSettingsLocked(settings)
}

func (db *Database) UpsertDebridSettings(settings *models.DebridSettings) (*models.DebridSettings, error) {
	db.debridSaveMu.Lock()
	defer db.debridSaveMu.Unlock()
	return db.upsertDebridSettingsLocked(settings)
}

// upsertDebridSettingsLocked is UpsertDebridSettings for a caller that holds debridSaveMu.
func (db *Database) upsertDebridSettingsLocked(settings *models.DebridSettings) (*models.DebridSettings, error) {
	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(settings).Error

	if err != nil {
		db.Logger.Error().Err(err).Msg("db: Failed to save debrid settings in the database")
		return nil, err
	}

	db.debridSettings.Set(settings)

	db.Logger.Debug().Msg("db: Debrid settings saved")
	return settings, nil
}

func (db *Database) GetDebridSettings() (*models.DebridSettings, bool) {

	if cached := db.debridSettings.Get(); cached != nil {
		return cached, true
	}

	var settings models.DebridSettings
	err := db.gormdb.Where("id = ?", 1).First(&settings).Error
	if err != nil {
		return nil, false
	}
	return &settings, true
}

func (db *Database) UpsertDummyDebridSettings(settings *models.DummyDebridSettings) (*models.DummyDebridSettings, error) {
	settings.ID = 1
	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(settings).Error

	if err != nil {
		db.Logger.Error().Err(err).Msg("db: Failed to save dummy debrid settings in the database")
		return nil, err
	}

	db.dummyDebridSettings.Set(settings)

	db.Logger.Debug().Msg("db: Dummy debrid settings saved")
	return settings, nil
}

func (db *Database) GetDummyDebridSettings() (*models.DummyDebridSettings, bool) {
	if cached := db.dummyDebridSettings.Get(); cached != nil {
		return cached, true
	}

	var settings models.DummyDebridSettings
	err := db.gormdb.Where("id = ?", 1).First(&settings).Error
	if err != nil {
		return nil, false
	}
	db.dummyDebridSettings.Set(&settings)
	return &settings, true
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func ResolveSettingsPathsPhysical(settings *models.Settings) {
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

func VirtualizeSettingsPaths(settings *models.Settings) {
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

// CloneSettings is copySettings (a copy that shares nothing with settings) with a nil
// LibraryPaths turned into an empty list: what the database row and the client's settings get,
// where the list is always present. GetSettings and the cache use copySettings, which keeps nil
// as nil so a reader sees exactly what was saved.
func CloneSettings(settings *models.Settings) *models.Settings {
	clone := copySettings(settings)
	if clone != nil && clone.Library != nil && clone.Library.LibraryPaths == nil {
		clone.Library.LibraryPaths = models.LibraryPaths{}
	}
	return clone
}
