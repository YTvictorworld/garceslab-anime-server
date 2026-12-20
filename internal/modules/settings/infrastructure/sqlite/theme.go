package sqlite

import (
	"seanime/internal/database/models"

	"github.com/goccy/go-json"
	"gorm.io/gorm/clause"
)

func (db *Store) GetTheme() (*models.Theme, error) {

	if cached := db.themeCache.Load(); cached != nil {
		return cached, nil
	}

	// A save that finishes while this read is in flight bumps the generation: the theme read
	// here may then be the one it replaced, so it is returned but not cached.
	generation := db.themeGeneration.Load()

	var theme models.Theme
	err := db.gormdb.Where("id = ?", 1).Find(&theme).Error

	if err != nil {
		return nil, err
	}

	if db.testHookThemeRead != nil {
		db.testHookThemeRead()
	}

	db.themeCacheMu.Lock()
	if db.themeGeneration.Load() == generation {
		db.themeCache.Store(&theme)
	}
	db.themeCacheMu.Unlock()

	return &theme, nil
}

// GetThemeCopy returns a copy of the theme settings.
// The copy will have the HomeItems removed.
func (db *Store) GetThemeCopy() (*models.Theme, error) {

	if cached := db.themeCopyCache.Load(); cached != nil {
		return cached, nil
	}

	generation := db.themeGeneration.Load()

	theme, err := db.GetTheme()
	if err != nil {
		return nil, err
	}

	marshaledTheme, err := json.Marshal(theme)
	if err != nil {
		return nil, err
	}

	var themeCopy models.Theme
	err = json.Unmarshal(marshaledTheme, &themeCopy)
	if err != nil {
		return nil, err
	}

	if db.testHookThemeCopyBuilt != nil {
		db.testHookThemeCopyBuilt()
	}

	// Cached only if no save finished since the generation read above (see GetTheme).
	db.themeCacheMu.Lock()
	if db.themeGeneration.Load() == generation {
		db.themeCopyCache.Store(&themeCopy)
	}
	db.themeCacheMu.Unlock()

	return &themeCopy, nil
}

// UpsertTheme updates the theme settings.
func (db *Store) UpsertTheme(settings *models.Theme) (*models.Theme, error) {

	err := db.gormdb.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		UpdateAll: true,
	}).Create(settings).Error

	if err != nil {
		db.Logger.Error().Err(err).Msg("db: Failed to save theme in the database")
		return nil, err
	}

	db.Logger.Debug().Msg("db: Theme saved")

	// The caches change together with the generation, so a read that started before this save
	// finished cannot store what it read afterwards.
	db.themeCacheMu.Lock()
	db.themeGeneration.Add(1)
	db.themeCache.Store(settings)
	db.themeCopyCache.Store(nil)
	db.themeCacheMu.Unlock()

	return settings, nil

}
