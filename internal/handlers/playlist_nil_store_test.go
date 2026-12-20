package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	anime "seanime/internal/library/entries"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

// mobile/ builds the app without core.ConfigOptions.NewPlaylists, so App.Playlists is nil. The
// playlist routes must answer a clear 503 instead of panicking on the nil store.
func TestPlaylistRoutesWithoutPlaylistStore(t *testing.T) {
	h := withTestSecurity(&Handler{App: &core.App{Config: &core.Config{}}})
	require.Nil(t, h.App.Playlists)

	for _, tc := range []struct {
		method string
		path   string
		body   string
		handle func(echo.Context) error
	}{
		{http.MethodPost, "/api/v1/playlist", `{"name":"queue","episodes":[]}`, h.HandleCreatePlaylist},
		{http.MethodGet, "/api/v1/playlists", ``, h.HandleGetPlaylists},
		{http.MethodPatch, "/api/v1/playlist", `{"dbId":1,"name":"queue","episodes":[]}`, h.HandleUpdatePlaylist},
		{http.MethodDelete, "/api/v1/playlist", `{"dbId":1}`, h.HandleDeletePlaylist},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		require.NotPanics(t, func() {
			require.NoError(t, tc.handle(echo.New().NewContext(req, rec)), tc.path)
		}, tc.method+" "+tc.path)
		require.Equal(t, http.StatusServiceUnavailable, rec.Code, tc.method+" "+tc.path)
		var res map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
		require.Equal(t, anime.ErrPlaylistsUnavailable.Error(), res["error"], tc.method+" "+tc.path)
	}
}
