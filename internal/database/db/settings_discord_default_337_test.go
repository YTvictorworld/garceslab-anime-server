package db_test

import (
	"seanime/internal/database/models"
	"seanime/internal/host/seanimedb"
	"seanime/internal/util"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Regression test for #337: Discord's "use the media title as the status" option had a gorm
// default (true), so gorm saved true whenever the option was false and turning it off never
// stuck: the returned value, the cache and the database row all said true.
func TestDiscordMediaTitleStatusTurnedOffSticks(t *testing.T) {
	dir := t.TempDir()
	database, err := seanimedb.OpenForTests(dir, "settings_test", util.NewLogger())
	require.NoError(t, err)

	in := savedSettings()
	in.Discord = &models.DiscordSettings{EnableRichPresence: true, RichPresenceUseMediaTitleStatus: true}
	_, err = database.UpsertSettings(in)
	require.NoError(t, err)

	in = savedSettings()
	in.Discord = &models.DiscordSettings{EnableRichPresence: true, RichPresenceUseMediaTitleStatus: false}
	out, err := database.UpsertSettings(in)
	require.NoError(t, err)
	assert.False(t, out.Discord.RichPresenceUseMediaTitleStatus, "the returned value")

	cached, err := database.GetSettings()
	require.NoError(t, err)
	assert.False(t, cached.Discord.RichPresenceUseMediaTitleStatus, "the cache")

	// Reopen the database, as a restart of the server does.
	reopened, err := seanimedb.OpenForTests(dir, "settings_test", util.NewLogger())
	require.NoError(t, err)
	loaded, err := reopened.GetSettings()
	require.NoError(t, err)
	require.NotNil(t, loaded.Discord)
	assert.False(t, loaded.Discord.RichPresenceUseMediaTitleStatus, "the database row")
	assert.True(t, loaded.Discord.EnableRichPresence)
	assert.Equal(t, cached.Discord, loaded.Discord, "the cache holds what the database holds")
}

// The option still starts on: the first save on a new installation (no settings row yet) saves
// it as true, as the gorm default did, with or without Discord settings. Later saves keep what
// they are given (see above).
func TestDiscordMediaTitleStatusStartsOnForNewSettings(t *testing.T) {
	for name, discord := range map[string]*models.DiscordSettings{
		"no Discord settings":    nil,
		"empty Discord settings": {EnableRichPresence: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			database, err := seanimedb.OpenForTests(dir, "settings_test", util.NewLogger())
			require.NoError(t, err)

			in := savedSettings()
			in.Discord = discord
			out, err := database.UpsertSettings(in)
			require.NoError(t, err)
			require.NotNil(t, out.Discord)
			assert.True(t, out.Discord.RichPresenceUseMediaTitleStatus, "the returned value")
			if discord != nil {
				assert.False(t, discord.RichPresenceUseMediaTitleStatus, "the caller's section is left as it is")
				assert.True(t, out.Discord.EnableRichPresence)
			}

			cached, err := database.GetSettings()
			require.NoError(t, err)
			require.NotNil(t, cached.Discord)
			assert.True(t, cached.Discord.RichPresenceUseMediaTitleStatus, "the cache")

			reopened, err := seanimedb.OpenForTests(dir, "settings_test", util.NewLogger())
			require.NoError(t, err)
			loaded, err := reopened.GetSettings()
			require.NoError(t, err)
			require.NotNil(t, loaded.Discord)
			assert.True(t, loaded.Discord.RichPresenceUseMediaTitleStatus, "the database row")
			assert.Equal(t, cached.Discord, loaded.Discord)
		})
	}
}

// A column DEFAULT only applies to an insert that leaves the column out. Without the gorm default,
// a save always writes the column, false included.
func TestSettingsSaveAlwaysWritesTheDiscordMediaTitleStatusColumn(t *testing.T) {
	database := newSettingsTestDatabase(t)
	in := savedSettings()
	in.Discord = &models.DiscordSettings{RichPresenceUseMediaTitleStatus: false}
	stmt := database.Handle().Gorm().Session(&gorm.Session{DryRun: true}).Create(in).Statement
	sql := stmt.SQL.String()
	columns := strings.Split(sql[strings.Index(sql, "(")+1:strings.Index(sql, ")")], ",")
	for i, column := range columns {
		if strings.Trim(column, " `\"") == "rich_presence_use_media_title_status" {
			require.Less(t, i, len(stmt.Vars))
			assert.Equal(t, false, stmt.Vars[i], "the value written for the column")
			return
		}
	}
	t.Fatalf("the insert leaves the column out: %s", sql)
}

// A database made before #337 has the column with DEFAULT true (opening it lets gorm's automatic
// table update drop that DEFAULT). Opening it keeps the stored value, and turning the option off
// sticks there too.
func TestDiscordMediaTitleStatusInADatabaseFromBefore337(t *testing.T) {
	dir := t.TempDir()
	database, err := seanimedb.OpenForTests(dir, "settings_test", util.NewLogger())
	require.NoError(t, err)
	_, err = database.UpsertSettings(savedSettings())
	require.NoError(t, err)
	// Give the column the DEFAULT the old gorm tag created, whatever the schema is now.
	require.NoError(t, database.Handle().Gorm().Exec(
		"ALTER TABLE settings RENAME COLUMN rich_presence_use_media_title_status TO old_title_status").Error)
	require.NoError(t, database.Handle().Gorm().Exec(
		"ALTER TABLE settings ADD COLUMN rich_presence_use_media_title_status numeric DEFAULT true").Error)
	require.NoError(t, database.Handle().Gorm().Exec(
		"UPDATE settings SET rich_presence_use_media_title_status = old_title_status").Error)
	require.NoError(t, database.Handle().Gorm().Exec("ALTER TABLE settings DROP COLUMN old_title_status").Error)

	reopened, err := seanimedb.OpenForTests(dir, "settings_test", util.NewLogger())
	require.NoError(t, err)
	loaded, err := reopened.GetSettings()
	require.NoError(t, err)
	require.NotNil(t, loaded.Discord)
	assert.True(t, loaded.Discord.RichPresenceUseMediaTitleStatus, "the stored value is kept")

	loaded.Discord.RichPresenceUseMediaTitleStatus = false
	_, err = reopened.UpsertSettings(loaded)
	require.NoError(t, err)

	again, err := seanimedb.OpenForTests(dir, "settings_test", util.NewLogger())
	require.NoError(t, err)
	got, err := again.GetSettings()
	require.NoError(t, err)
	assert.False(t, got.Discord.RichPresenceUseMediaTitleStatus)
}
