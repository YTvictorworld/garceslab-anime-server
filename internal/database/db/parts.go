package db

import (
	"seanime/internal/database/models"
	sharedsettings "seanime/internal/shared/settings"
)

// The parts of the app database: each is the table code of the module that owns the tables
// (internal/archtest/table_owners.txt), in that module's infrastructure (refactor step S-19 (c)).
// internal/host builds them through the modules and passes them to New in Parts; the Database
// has their methods, so the legacy code calls them as before.

// AppSettings is the settings module's part: the app settings and the theme
// (internal/modules/settings/infrastructure/sqlite).
type AppSettings interface {
	SettingsStore() *sharedsettings.Store[models.Settings]
	UpsertSettings(settings *models.Settings) (*models.Settings, error)
	GetSettings() (*models.Settings, error)
	UpsertNakamaSettings(nakamaSettings *models.NakamaSettings) (*models.NakamaSettings, error)
	GetLibraryPathFromSettings() (string, error)
	GetAdditionalLibraryPathsFromSettings() ([]string, error)
	GetAllLibraryPathsFromSettings() ([]string, error)
	AllLibraryPathsFromSettings(settings *models.Settings) *[]string
	AutoUpdateProgressIsEnabled() (bool, error)
	GetTheme() (*models.Theme, error)
	GetThemeCopy() (*models.Theme, error)
	UpsertTheme(settings *models.Theme) (*models.Theme, error)
}

// Parts are the modules' parts of the app database (see AppSettings and the others). Every one is
// required.
type Parts struct {
	AppSettings AppSettings
}
