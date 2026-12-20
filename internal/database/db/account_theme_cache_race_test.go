package db_test

import (
	"sync"
	"testing"

	"seanime/internal/database/models"

	"github.com/stretchr/testify/require"
)

// Regression test: the AniList account and the theme were cached in package variables, read and
// written without a lock (the status route reads the account while a login saves it; every page
// reads the theme while the settings page saves it), and shared by every Database in the process.
// With go test -race this test fails on the code before the fix.
func TestAccountAndThemeCachesConcurrentReadsAndSaves(t *testing.T) {
	database := newSettingsTestDatabase(t)
	_, err := database.UpsertAccount(&models.Account{BaseModel: models.BaseModel{ID: 1}, Username: "user", Token: "token", Viewer: []byte("{}")})
	require.NoError(t, err)
	_, err = database.UpsertTheme(&models.Theme{BaseModel: models.BaseModel{ID: 1}, AccentColor: "#000000"})
	require.NoError(t, err)

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(4)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				acc, err := database.GetAccount()
				if err != nil || acc == nil || acc.Username != "user" {
					t.Errorf("GetAccount = %+v, %v; want the saved account", acc, err)
					return
				}
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if _, err := database.UpsertAccount(&models.Account{BaseModel: models.BaseModel{ID: 1}, Username: "user", Token: "token", Viewer: []byte("{}")}); err != nil {
					t.Errorf("UpsertAccount: %v", err)
					return
				}
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if theme, err := database.GetTheme(); err != nil || theme == nil {
					t.Errorf("GetTheme = %+v, %v", theme, err)
					return
				}
				if theme, err := database.GetThemeCopy(); err != nil || theme == nil {
					t.Errorf("GetThemeCopy = %+v, %v", theme, err)
					return
				}
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if _, err := database.UpsertTheme(&models.Theme{BaseModel: models.BaseModel{ID: 1}, AccentColor: "#000000"}); err != nil {
					t.Errorf("UpsertTheme: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// The caches belong to one database: another database in the same process (tests, the migration
// tool) never sees this one's account or theme.
func TestAccountAndThemeCachesArePerDatabase(t *testing.T) {
	first := newSettingsTestDatabase(t)
	_, err := first.UpsertAccount(&models.Account{BaseModel: models.BaseModel{ID: 1}, Username: "first", Token: "token", Viewer: []byte("{}")})
	require.NoError(t, err)
	_, err = first.UpsertTheme(&models.Theme{BaseModel: models.BaseModel{ID: 1}, AccentColor: "#111111"})
	require.NoError(t, err)

	second := newSettingsTestDatabase(t)
	_, err = second.GetAccount()
	require.Error(t, err, "the second database has no account")
	theme, err := second.GetTheme()
	require.NoError(t, err)
	require.Empty(t, theme.AccentColor, "the second database has no theme saved")
	themeCopy, err := second.GetThemeCopy()
	require.NoError(t, err)
	require.Empty(t, themeCopy.AccentColor)
}
