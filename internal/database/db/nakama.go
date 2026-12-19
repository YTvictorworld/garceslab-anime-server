package db

import (
	"seanime/internal/database/models"
)

func (db *Database) UpsertNakamaSettings(nakamaSettings *models.NakamaSettings) (*models.NakamaSettings, error) {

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

	_, err = db.UpsertSettings(&next)
	if err != nil {
		return nil, err
	}

	return nakamaSettings, nil
}
