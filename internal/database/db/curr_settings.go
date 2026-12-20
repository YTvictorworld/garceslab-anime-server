package db

import (
	"seanime/internal/database/models"
	sharedsettings "seanime/internal/shared/settings"
	"sync/atomic"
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
