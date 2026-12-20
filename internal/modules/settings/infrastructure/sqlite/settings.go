package sqlite

import (
	"seanime/internal/database/models"
	sharedsettings "seanime/internal/shared/settings"
	"seanime/internal/util"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store reads and writes the settings module's tables in seanime.db: the app settings (settings)
// and the theme (themes). It caches both (refactor step S-19 (c): it was the settings part of
// internal/database/db.Database). The app database of the legacy code (db.Database) uses it.
type Store struct {
	gormdb *gorm.DB
	Logger *zerolog.Logger
	// settings caches the app settings (GetSettings, UpsertSettings): the store internal/host
	// created for the server (refactor step S-07).
	settings *sharedsettings.Store[models.Settings]
	// saveMu serialises the saves of the app settings: each save reads the stored secrets,
	// merges them and writes (#288), and two saves interleaved could bring back a secret the
	// other one removed.
	saveMu sync.Mutex
	// themeCache and themeCopyCache cache the theme and its copy without the home items.
	themeCache     atomic.Pointer[models.Theme]
	themeCopyCache atomic.Pointer[models.Theme]
	// themeGeneration counts the theme saves; a read stores into the caches only if no save
	// finished since it started, checked under themeCacheMu (a read that raced a save would
	// otherwise cache the theme the save replaced).
	themeGeneration atomic.Uint64
	themeCacheMu    sync.Mutex
	// themeSaveMu makes a theme save (the write and the cache update) one unit.
	themeSaveMu sync.Mutex
	// testHookMerged is called by a save right after it merged the stored secrets into what it
	// saves (tests).
	testHookMerged func()
	// testHookThemeRead and testHookThemeCopyBuilt are called by GetTheme after it read the
	// theme from the database and by GetThemeCopy after it built the copy, right before they
	// cache it (tests).
	testHookThemeRead      func()
	testHookThemeCopyBuilt func()
	// testHookThemeSaved is called by a theme save after it wrote the database, right before it
	// updates the caches (tests).
	testHookThemeSaved func()
}

// NewStore builds the store on seanime.db (gormdb), caching the app settings in settings (nil:
// a new, empty store).
func NewStore(gormdb *gorm.DB, logger *zerolog.Logger, settings *sharedsettings.Store[models.Settings]) *Store {
	if settings == nil {
		settings = sharedsettings.NewStore[models.Settings]()
	}
	return &Store{gormdb: gormdb, Logger: logger, settings: settings}
}

// SettingsStore is the store that caches the app settings of this database.
func (db *Store) SettingsStore() *sharedsettings.Store[models.Settings] {
	return db.settings
}

// UpsertSettings saves the app settings and caches them. Clients and plugins never get the
// settings' passwords and API keys (#288), so they save them back empty: an empty secret keeps the
// stored one, a new one replaces it and a Clear... flag removes it (models.Settings.KeepStoredSecrets),
// for every caller.
func (db *Store) UpsertSettings(settings *models.Settings) (*models.Settings, error) {
	db.saveMu.Lock()
	defer db.saveMu.Unlock()
	return db.upsertSettingsLocked(settings)
}

// upsertSettingsLocked is UpsertSettings for a caller that holds settingsSaveMu.
func (db *Store) upsertSettingsLocked(settings *models.Settings) (*models.Settings, error) {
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
		settings = models.DetachSharedSections(settings, prev)
		settings.KeepStoredSecrets(prev)
		// No settings are stored yet (a new installation): "use the media title as the status"
		// starts on, as the gorm default made it before. Once the row exists, every save keeps
		// what it is given (#337).
		if prev.ID == 0 {
			turnDiscordMediaTitleStatusOn(settings)
		}
		if db.testHookMerged != nil {
			db.testHookMerged()
		}
	}
	if settings != nil && settings.Torrent != nil {
		settings.Torrent.QBittorrentHost = strings.TrimSpace(strings.Trim(settings.Torrent.QBittorrentHost, "\""))
		settings.Torrent.TransmissionHost = strings.TrimSpace(strings.Trim(settings.Torrent.TransmissionHost, "\""))
		settings.Torrent.QBittorrentPath = strings.TrimSpace(strings.Trim(settings.Torrent.QBittorrentPath, "\""))
		settings.Torrent.TransmissionPath = strings.TrimSpace(strings.Trim(settings.Torrent.TransmissionPath, "\""))
	}
	dbSettings := models.CloneSettings(settings)
	models.VirtualizeSettingsPaths(dbSettings)

	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(dbSettings).Error

	if err != nil {
		db.Logger.Error().Err(err).Msg("db: Failed to save settings in the database")
		return nil, err
	}

	models.ResolveSettingsPathsPhysical(settings)
	// The cache gets its own copy: the caller keeps settings and may change it later (#331).
	db.settings.Set(models.CopySettings(settings))

	db.Logger.Debug().Msg("db: Settings saved")
	return settings, nil
}

// turnDiscordMediaTitleStatusOn turns RichPresenceUseMediaTitleStatus on in s (with the default
// Discord settings when s has none). Like the rest of a save, it changes s itself, which the save
// returns and caches; it never writes into the Discord section s points to, which the caller may
// hold.
func turnDiscordMediaTitleStatusOn(s *models.Settings) {
	if s.Discord == nil {
		s.Discord = models.NewDiscordSettings()
		return
	}
	discord := *s.Discord
	discord.RichPresenceUseMediaTitleStatus = true
	s.Discord = &discord
}

// Test hooks: called by a save right after it merged the stored secrets into what it saves.

func (db *Store) GetSettings() (*models.Settings, error) {

	if cached := db.settings.Get(); cached != nil {
		return models.CopySettings(cached), nil
	}

	var settings models.Settings
	err := db.gormdb.Where("id = ?", 1).Find(&settings).Error

	if err != nil {
		return nil, err
	}

	models.ResolveSettingsPathsPhysical(&settings)

	db.settings.Set(&settings)
	return models.CopySettings(&settings), nil
}

// copySettings returns a copy of s that shares nothing with it: every section and slice is
// copied, and nil ones stay nil.

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (db *Store) GetLibraryPathFromSettings() (string, error) {
	settings, err := db.GetSettings()
	if err != nil {
		return "", err
	}
	return util.ResolvePhysicalPath(settings.Library.LibraryPath), nil
}

func (db *Store) GetAdditionalLibraryPathsFromSettings() ([]string, error) {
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

func (db *Store) GetAllLibraryPathsFromSettings() ([]string, error) {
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

func (db *Store) AllLibraryPathsFromSettings(settings *models.Settings) *[]string {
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

func (db *Store) AutoUpdateProgressIsEnabled() (bool, error) {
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
