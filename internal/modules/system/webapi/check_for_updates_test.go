package webapi

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/database/models"
	"seanime/internal/host/legacyapp"
	"seanime/internal/updater"
	"seanime/internal/util"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// "Check for updates" read the settings without checking them: until they are first saved (a new
// server, the mobile server) they are nil, and the route panicked (answered as a 500 by the
// recover middleware). It failed that way on the old code (#348). Without settings the update
// check is on, its default; the answer is the one the route gives with settings (this build has
// updates switched off, so no update).

func checkForUpdates(t *testing.T, app *core.App) *httptest.ResponseRecorder {
	t.Helper()
	h := NewHandler(Deps{App: legacyapp.New(app), Security: noSecurity{}, Profiles: noProfileHooks{}})
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(httptest.NewRequest(http.MethodPost, "/api/v1/check-for-updates", nil), rec)
	require.NotPanics(t, func() { require.NoError(t, h.HandleCheckForUpdates(c)) })
	return rec
}

func TestCheckForUpdatesWithoutSettings(t *testing.T) {
	rec := checkForUpdates(t, &core.App{Updater: updater.New("1.0.0", util.NewLogger(), nil)})
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"data":null}`, rec.Body.String())
}

func TestCheckForUpdatesWithSettings(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		app := &core.App{Updater: updater.New("1.0.0", util.NewLogger(), nil)}
		app.SetSettings(&models.Settings{Library: &models.LibrarySettings{DisableUpdateCheck: disabled}})
		rec := checkForUpdates(t, app)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.JSONEq(t, `{"data":null}`, rec.Body.String())
	}
}

// Without an updater there is nothing to check: the empty update the route answers on errors.
func TestCheckForUpdatesWithoutUpdater(t *testing.T) {
	rec := checkForUpdates(t, &core.App{})
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"data":{`)
}
