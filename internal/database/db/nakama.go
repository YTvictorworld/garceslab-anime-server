package db

import (
	"seanime/internal/database/models"
)

func (db *Database) UpsertNakamaSettings(nakamaSettings *models.NakamaSettings) (*models.NakamaSettings, error) {
	// The read and the save happen under the settings' save lock, so no other save comes between.
	db.settingsSaveMu.Lock()
	defer db.settingsSaveMu.Unlock()

	// Get current settings
	currentSettings, err := db.GetSettings()
	if err != nil {
		return nil, err
	}

	// Update a copy: the settings GetSettings returns are cached and shared, and UpsertSettings
	// reads them to keep the stored Nakama passwords when nakamaSettings has none (#288).
	next := *currentSettings
	nakama := *nakamaSettings
	next.Nakama = &nakama

	_, err = db.upsertSettingsLocked(&next)
	if err != nil {
		return nil, err
	}

	return nakamaSettings, nil
}
