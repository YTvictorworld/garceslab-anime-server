package handlers

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/events"
	"seanime/internal/shared/parking"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

// Without viewer sessions (no profiles), the manual tracking routes and sync-current-progress
// were the old global manual tracking of the desktop playback manager, which is parked
// (internal/parked/mediaplayers): they answer 501 feature_parked. With viewer sessions they keep
// the per-device tracking of the TV's direct play (TestThreeViewersDirectPlayThroughTheRoutes).
func TestManualTrackingWithoutViewerSessionsIsParked(t *testing.T) {
	h := &Handler{App: &core.App{Config: &core.Config{}}}
	want := `{"error":"Manual progress tracking: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"

	for _, tc := range []struct {
		path   string
		body   string
		handle func(echo.Context) error
	}{
		{"/api/v1/playback-manager/manual-tracking/start", `{"mediaId":1,"episodeNumber":1,"clientId":"web"}`, h.HandlePlaybackStartManualTracking},
		{"/api/v1/playback-manager/manual-tracking/cancel", `{"mediaId":1,"episodeNumber":1}`, h.HandlePlaybackCancelManualTracking},
		{"/api/v1/playback-manager/sync-current-progress", `{}`, h.HandlePlaybackSyncCurrentProgress},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		require.NoError(t, tc.handle(echo.New().NewContext(req, rec)), tc.path)
		require.Equal(t, http.StatusNotImplemented, rec.Code, tc.path)
		require.Equal(t, want, rec.Body.String(), tc.path)
	}
}

// sync-current-progress through the routes: without viewer sessions it is the parked global
// tracking (501 feature_parked); with viewer sessions, a device that tracks nothing gets a plain
// 404, not "parked", and a device that tracks an episode still saves it.
func TestSyncCurrentProgressThroughTheRoutes(t *testing.T) {
	t.Run("without viewer sessions it is parked", func(t *testing.T) {
		env := newProfilesTestEnv(t)
		require.Nil(t, env.app.ViewerSessions())
		code, res := env.call(http.MethodPost, "/api/v1/playback-manager/sync-current-progress", "web", "", map[string]any{})
		require.Equal(t, http.StatusNotImplemented, code, res)
		require.Equal(t, parking.Code, res["code"])
	})

	t.Run("with viewer sessions and nothing tracked it is a 404", func(t *testing.T) {
		env, _, _ := newViewersEnv(t)
		_, token := env.session("Ana", "tv-ana")
		code, res := env.call(http.MethodPost, "/api/v1/playback-manager/sync-current-progress", "tv-ana", token, map[string]any{})
		require.Equal(t, http.StatusNotFound, code, res)
		require.Equal(t, "nothing is being tracked on this device", res["error"])
		require.NotEqual(t, parking.Code, res["code"])

		// A device that tracks an episode still saves it.
		code, res = startDirect(env, "tv-ana", token, 1)
		require.Equal(t, http.StatusOK, code, res)
		code, res = env.call(http.MethodPost, "/api/v1/playback-manager/manual-tracking/start", "tv-ana", token,
			map[string]any{"mediaId": 1, "episodeNumber": 1, "clientId": "tv-ana"})
		require.Equal(t, http.StatusOK, code, res)
		code, res = env.call(http.MethodPost, "/api/v1/playback-manager/sync-current-progress", "tv-ana", token, map[string]any{})
		require.Equal(t, http.StatusOK, code, res)
		require.EqualValues(t, 1, res["data"])

		// Saving ended the tracking: a second sync has nothing left.
		code, _ = env.call(http.MethodPost, "/api/v1/playback-manager/sync-current-progress", "tv-ana", token, map[string]any{})
		require.Equal(t, http.StatusNotFound, code)
	})
}

// A debrid or torrent stream start for the parked desktop media player (playbackType "default")
// is refused up front with 501 feature_parked: no viewer session, no debrid call, no stream
// events, instead of doing all the work and failing at the very end.
func TestDesktopPlayerStreamStartsAreRefusedUpFront(t *testing.T) {
	env, ws, _ := newViewersEnv(t)
	_, token := env.session("Ana", "tv-ana")
	want := "Desktop media players: this feature is parked in Garceslab Anime"
	torrent := map[string]any{"name": "torrent-hash1", "infoHash": "hash1", "magnetLink": "magnet:?xt=urn:btih:hash1"}

	code, res := env.call(http.MethodPost, "/api/v1/debrid/stream/start", "tv-ana", token, map[string]any{
		"mediaId": 1, "episodeNumber": 1, "aniDBEpisode": "1", "fileId": "1",
		"playbackType": "default", "clientId": "tv-ana", "torrent": torrent,
	})
	require.Equal(t, http.StatusNotImplemented, code, res)
	require.Equal(t, parking.Code, res["code"])
	require.Equal(t, want, res["error"])
	require.Zero(t, env.app.ViewerSessions().Count(), "no viewer session was taken")
	require.Empty(t, env.app.DebridClientRepository.DirectStreamClientIds())

	// The torrent streaming repository isn't even set up here: the start never reaches it.
	code, res = env.call(http.MethodPost, "/api/v1/torrentstream/start", "tv-ana", token, map[string]any{
		"mediaId": 1, "episodeNumber": 1, "aniDBEpisode": "1", "autoSelect": false,
		"playbackType": "default", "clientId": "tv-ana", "torrent": torrent,
	})
	require.Equal(t, http.StatusNotImplemented, code, res)
	require.Equal(t, parking.Code, res["code"])
	require.Equal(t, want, res["error"])

	for _, e := range ws.events() {
		require.NotEqual(t, events.DebridStreamState, e.kind, "no stream state was sent")
		require.NotEqual(t, events.TorrentStreamState, e.kind, "no stream state was sent")
	}
}
