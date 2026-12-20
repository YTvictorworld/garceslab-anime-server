package db_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Review of #288: UpsertSettings ignored a failed read of the stored settings, so a save with
// empty secrets (what every client sends) then had nothing to keep and wiped them. It now fails
// instead, and the stored secrets stay.
func TestUpsertSettingsFailsWhenTheStoredSettingsCantBeRead(t *testing.T) {
	database := newSettingsTestDatabase(t)
	_, err := database.UpsertSettings(settingsWithSecrets())
	require.NoError(t, err)
	forgetCachedSettings(t, database) // the next save must read the database

	// Reads fail; writes still work.
	const cb = "test:fail-settings-read"
	require.NoError(t, database.Handle().Gorm().Callback().Query().Before("gorm:query").Register(cb, func(tx *gorm.DB) {
		_ = tx.AddError(errors.New("fake read failure"))
	}))
	_, err = database.UpsertSettings(savedSettings())
	assert.Error(t, err, "a save went on without the stored secrets")
	require.NoError(t, database.Handle().Gorm().Callback().Query().Remove(cb))

	forgetCachedSettings(t, database)
	got, err := database.GetSettings()
	require.NoError(t, err)
	assert.Equal(t, allFakeDBSecrets, secretsOf(got), "the stored secrets were wiped")
}
