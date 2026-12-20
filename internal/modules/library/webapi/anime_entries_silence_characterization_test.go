package webapi

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/host/legacyapp"
	"seanime/internal/testutil"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Characterization test (refactor step S-19): silencing an anime's missing episodes, through the
// "row not found" path of the database. The handlers stop importing GORM in S-19; the answers must
// stay the same: false while the anime isn't silenced, true when the toggle adds or removes it,
// and the silenced row while it is.
func TestCharacterizationAnimeEntrySilenceStatus(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	logger := zerolog.Nop()
	database, err := testutil.OpenDatabase("", "seanime", &logger)
	require.NoError(t, err)
	h := NewWebHandler(WebDeps{App: legacyapp.New(&core.App{Logger: &logger, Database: database})})
	e := echo.New()
	e.JSONSerializer = &core.CustomJSONSerializer{}

	status := func(id string) (int, string) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/library/anime-entry/silence/"+id, nil)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		c.SetParamNames("id")
		c.SetParamValues(id)
		require.NoError(t, h.HandleGetAnimeEntrySilenceStatus(c))
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}
	toggle := func(body string) (int, string) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/library/anime-entry/silence", strings.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		require.NoError(t, h.HandleToggleAnimeEntrySilenceStatus(e.NewContext(req, rec)))
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}

	code, body := status("21")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, `{"data":false}`, body, "not silenced: the row isn't found")

	code, body = toggle(`{"mediaId":21}`)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, `{"data":true}`, body, "the toggle adds the row")

	code, body = status("21")
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"id":21`, "silenced: the row")

	code, body = toggle(`{"mediaId":21}`)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, `{"data":true}`, body, "the toggle removes the row")

	code, body = status("21")
	assert.Equal(t, `{"data":false}`, body, "not silenced again")

	code, body = status("x")
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.Equal(t, `{"error":"invalid id"}`, body)
}
