package webapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

// Batch 4 (#100): during direct play the browser has no playback session telling it its network;
// it asks. Anything unknown counts as the internet.
func TestPlaybackNetwork(t *testing.T) {
	for net, want := range map[string]string{"lan": "lan", "tailnet": "tailnet", "internet": "internet", "": "internet", "weird": "internet"} {
		h := &Handler{}
		h.ports.Network = func(echo.Context) string { return net }
		rec := httptest.NewRecorder()
		c := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/api/v1/playback/network", nil), rec)
		require.NoError(t, h.HandleGetPlaybackNetwork(c))
		require.JSONEq(t, `{"data":{"network":"`+want+`"}}`, rec.Body.String(), net)
	}
}
