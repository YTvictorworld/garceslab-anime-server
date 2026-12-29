package webapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"seanime/internal/core"
	"seanime/internal/host/legacyapp"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// #376 review (the TV's native HLS player): a request that names no client (no header, no
// cookie) gets a new id from the middleware; the playback links must tell that apart from a
// request that named one, so the session's token alone opens them.
func TestTheRequestSaysWhetherItNamedItsClient(t *testing.T) {
	logger := zerolog.Nop()
	h := NewHandler(Deps{App: legacyapp.New(&core.App{Config: &core.Config{}, Logger: &logger, ClientIdentitySecret: "secret"})})
	e := echo.New()
	var lastHeaders http.Header
	run := func(req *http.Request) (presented, resolved string) {
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		_ = h.ClientIdentityMiddleware(func(c echo.Context) error {
			presented, resolved = RequestPresentedClientID(c), RequestClientID(c)
			return nil
		})(c)
		lastHeaders = rec.Header()
		return presented, resolved
	}

	native := httptest.NewRequest(http.MethodGet, "/api/v1/playback/hls/s1/master.m3u8?token=T&r=0", nil)
	presented, resolved := run(native)
	require.Empty(t, presented, "a native player names no client")
	require.NotEmpty(t, resolved, "the middleware still gives it one")
	// #376 final review: no new identity for it (it could keep the cookie and look like another
	// device later; and one per segment).
	require.Empty(t, lastHeaders.Values("Set-Cookie"))
	require.Empty(t, lastHeaders.Get(clientIdHeaderName))

	other := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	run(other)
	require.NotEmpty(t, lastHeaders.Values("Set-Cookie"), "any other request without a client still gets one")

	// #397: the cookie is the browser's while a session is a tab's, so the playback links don't
	// go by it (the token opens them, as for a request without the cookie), and don't move it.
	withCookie := httptest.NewRequest(http.MethodGet, "/api/v1/playback/hls/s1/master.m3u8?token=T", nil)
	withCookie.AddCookie(&http.Cookie{Name: clientIdCookieName, Value: "laptop"})
	presented, _ = run(withCookie)
	require.Empty(t, presented, "the cookie doesn't name the device of a playback link")
	require.Empty(t, lastHeaders.Values("Set-Cookie"))

	// A request that names its device with the header still must be the session's viewer.
	proof := generateClientIdentityProof(h.App, "tv-1")
	withHeader := httptest.NewRequest(http.MethodGet, "/api/v1/playback/hls/s1/master.m3u8?token=T", nil)
	withHeader.Header.Set(clientIdHeaderName, "tv-1")
	withHeader.Header.Set(clientIdProofHeaderName, proof)
	presented, _ = run(withHeader)
	require.Equal(t, "tv-1", presented)
}

// The playback links answer CORS for any origin without credentials (the TV's app runs from
// file://, origin "null"); every other route keeps the trusted origins only.
func TestPlaybackLinksAllowAnyOrigin(t *testing.T) {
	logger := zerolog.Nop()
	h := NewHandler(Deps{App: legacyapp.New(&core.App{Config: &core.Config{}, Logger: &logger})})
	e := echo.New()
	e.Use(h.CORS())
	e.GET("/*", func(c echo.Context) error { return c.NoContent(http.StatusOK) })
	preflight := func(path string) http.Header {
		req := httptest.NewRequest(http.MethodOptions, path, nil)
		req.Header.Set("Origin", "null")
		req.Header.Set("Access-Control-Request-Method", http.MethodGet)
		req.Header.Set("Access-Control-Request-Headers", "x-seanime-client-id")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec.Header()
	}
	got := preflight("/api/v1/playback/hls/s1/master.m3u8")
	require.Equal(t, "*", got.Get("Access-Control-Allow-Origin"))
	require.Empty(t, got.Get("Access-Control-Allow-Credentials"))
	require.Contains(t, got.Get("Access-Control-Allow-Headers"), clientIdHeaderName)

	other := preflight("/api/v1/settings")
	require.Empty(t, other.Get("Access-Control-Allow-Origin"), "other routes keep the trusted origins")
}
