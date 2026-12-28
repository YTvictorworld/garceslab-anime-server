package host

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/ziflex/lecho/v3"
)

// Test-server run (#100): the request log printed a font's link with the stream's whole token
// (`uri=/api/v1/directstream/att/<font>?token=<142 chars>`). The token is hidden; the rest of
// the fields stay.
func TestRequestLogHidesTheAddressSecrets(t *testing.T) {
	var buf bytes.Buffer
	logger := lecho.From(zerolog.New(&buf).Level(zerolog.TraceLevel), lecho.WithLevel(0))
	e := echo.New()
	e.Use(lecho.Middleware(lecho.Config{Logger: logger, SkipDefaultFields: true,
		BeforeNext: func(c echo.Context) { c.Set(requestStartKey, time.Now()) }, AfterNextEnricher: requestLogFields}))
	e.GET("/api/v1/directstream/att/:name", func(c echo.Context) error { return c.String(http.StatusOK, "font") })

	token := "FAKE-PLAYBACK-TOKEN-" + strings.Repeat("SECRET", 6) // built here: not a literal secret scanners flag
	req := httptest.NewRequest(http.MethodGet, "/api/v1/directstream/att/Font.ttf?id=7&token="+token, nil)
	req.Header.Set("Referer", "http://192.0.2.1/player?token="+token)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	line := buf.String()
	require.False(t, strings.Contains(line, "SECRET"), "the token is in the log: %s", line)
	require.Contains(t, line, `"uri":"/api/v1/directstream/att/Font.ttf?id=7&token=<hidden>"`)
	require.Contains(t, line, `"method":"GET"`)
	require.Contains(t, line, `"status":200`)
	require.Contains(t, line, `"latency_human":`)
	require.Contains(t, line, `"bytes_out":"4"`)
}
