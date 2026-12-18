package webapi

import (
	"net/http"
	"net/http/httptest"
	"seanime/internal/modules/playback/application/manualtracking"
	"seanime/internal/modules/profiles/contracts/sessions"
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
	h := NewHandler(manualtracking.New(manualtracking.Ports{Viewers: func() sessions.Registry { return nil }}), nil, Ports{})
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
