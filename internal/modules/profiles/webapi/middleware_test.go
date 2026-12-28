package webapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/profiles/infrastructure/sqlite"
	"seanime/internal/modules/profiles/testenv"
	"strconv"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestService(t *testing.T) (*sqlite.Service, *struct{}) {
	t.Helper()
	return testenv.Open(t, t.TempDir(), sqlite.Options{}).Service, nil
}

const avatar = testenv.Avatar

type CreateInput = profiles.CreateInput

// newTestEcho mounts the middleware with the client id taken from a test header.
func newTestEcho(s *sqlite.Service) *echo.Echo {
	e := echo.New()
	mw := Middleware(s, s.Lane(), MiddlewareConfig{
		ClientID: func(c echo.Context) string { return c.Request().Header.Get("X-Test-Client") },
	})
	handler := func(c echo.Context) error {
		id := profiles.IDFromContext(c.Request().Context())
		return c.JSON(200, map[string]int64{"profileId": id})
	}
	v1 := e.Group("/api/v1", mw)
	v1.GET("/status", handler)
	v1.GET("/profiles", handler)
	v1.POST("/profiles/:id/select", handler)
	v1.GET("/anilist/collection", handler)
	v1.GET("/directstream/stream", handler)
	v1.HEAD("/directstream/stream", handler)
	e.GET("/events", handler, mw)
	return e
}

func do(e *echo.Echo, method, target, client string, mutate func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	if client != "" {
		req.Header.Set("X-Test-Client", client)
	}
	if mutate != nil {
		mutate(req)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestMiddleware(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	p, err := s.Create(ctx, CreateInput{Name: "Ana", AvatarID: avatar})
	require.NoError(t, err)
	sess, err := s.Select(ctx, p.ID, "", "c1", "web")
	require.NoError(t, err)
	e := newTestEcho(s)

	withHeader := func(r *http.Request) { r.Header.Set(HeaderName, sess.ProfileToken) }
	withCookie := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: CookieName, Value: sess.ProfileToken}) }
	expectProfile := `{"profileId":` + strconv.FormatInt(p.ID, 10) + `}`

	for _, enforce := range []bool{false, true} {
		s.SetEnforced(enforce)
		name := map[bool]string{false: "enforce off", true: "enforce on"}[enforce]
		t.Run(name, func(t *testing.T) {
			// Header and cookie resolve the profile.
			rec := do(e, "GET", "/api/v1/anilist/collection", "c1", withHeader)
			assert.Equal(t, 200, rec.Code)
			assert.JSONEq(t, expectProfile, rec.Body.String())
			rec = do(e, "GET", "/api/v1/anilist/collection", "c1", withCookie)
			assert.Equal(t, 200, rec.Code)
			assert.JSONEq(t, expectProfile, rec.Body.String())

			// ?profile= only on /events.
			rec = do(e, "GET", "/events?profile="+sess.ProfileToken, "c1", nil)
			assert.JSONEq(t, expectProfile, rec.Body.String())
			rec = do(e, "GET", "/api/v1/anilist/collection?profile="+sess.ProfileToken, "c1", nil)
			if enforce {
				assert.Equal(t, 401, rec.Code)
			} else {
				assert.JSONEq(t, `{"profileId":0}`, rec.Body.String())
			}

			// A token from another client is ignored.
			rec = do(e, "GET", "/api/v1/anilist/collection", "c2", withHeader)
			if enforce {
				assert.Equal(t, 401, rec.Code)
				assert.JSONEq(t, `{"error":"PROFILE_REQUIRED"}`, rec.Body.String())
			} else {
				assert.Equal(t, 200, rec.Code)
				assert.JSONEq(t, `{"profileId":0}`, rec.Body.String())
			}

			// No token: user-data routes depend on the flag, public routes always pass.
			rec = do(e, "GET", "/api/v1/anilist/collection", "c1", nil)
			assert.Equal(t, map[bool]int{false: 200, true: 401}[enforce], rec.Code)
			for _, target := range []struct{ method, path string }{
				{"GET", "/api/v1/status"},
				{"GET", "/api/v1/profiles"},
				{"POST", "/api/v1/profiles/1/select"},
				{"GET", "/api/v1/directstream/stream"},
				{"HEAD", "/api/v1/directstream/stream"},
				{"GET", "/events"},
			} {
				rec = do(e, target.method, target.path, "c1", nil)
				assert.Equal(t, 200, rec.Code, target)
			}
		})
	}
}

func TestIsPublicRoute(t *testing.T) {
	assert.True(t, IsPublicRoute("GET", "/api/v1/status"))
	assert.True(t, IsPublicRoute("POST", "/api/v1/profiles"))
	// #376 review: a native HLS player sends no profile header; the session's token opens it.
	assert.True(t, IsPublicRoute("GET", "/api/v1/playback/hls/s1/master.m3u8"))
	assert.False(t, IsPublicRoute("GET", "/api/v1/playback/sessions/s1"), "the session API needs the profile")
	assert.False(t, IsPublicRoute("PATCH", "/api/v1/profiles/:id"))
	assert.False(t, IsPublicRoute("DELETE", "/api/v1/profiles/:id"))
	assert.False(t, IsPublicRoute("PUT", "/api/v1/profiles/:id/pin"))
	assert.True(t, IsPublicRoute("GET", "/api/v1/mediastream/transcode/*"))
	assert.True(t, IsPublicRoute("GET", "/api/v1/anilist/media-details/:id"))
	assert.False(t, IsPublicRoute("POST", "/api/v1/anilist/list-entry"))
	assert.True(t, IsPublicRoute("GET", "/api/v1/search/suggest"))
	assert.True(t, IsPublicRoute("GET", "/api/v1/anime/episode-tags/:id"))
	assert.False(t, IsPublicRoute("GET", "/api/v1/continuity/history"))
	assert.False(t, IsPublicRoute("GET", "/api/v1/continuity/episodes"))
	assert.False(t, IsPublicRoute("GET", "/api/v1/continuity/episodes/:mediaId"))
	assert.False(t, IsPublicRoute("GET", "/api/v1/settings"))
}

func TestTokenFromRequestPrecedence(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/events?profile=query", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: "cookie"})
	assert.Equal(t, "query", TokenFromRequest(req), "on /events the tab's ?profile= wins over the shared cookie")

	req.Header.Set(HeaderName, "header")
	assert.Equal(t, "header", TokenFromRequest(req))

	req = httptest.NewRequest(http.MethodGet, "/events", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: "cookie"})
	assert.Equal(t, "cookie", TokenFromRequest(req))

	req = httptest.NewRequest(http.MethodGet, "/api/v1/status?profile=query", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: "cookie"})
	assert.Equal(t, "cookie", TokenFromRequest(req), "?profile= is only read on /events")
}

func TestMiddlewareTakesTheLane(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	pa, err := s.Create(ctx, CreateInput{Name: "Ana", AvatarID: avatar})
	require.NoError(t, err)
	pb, err := s.Create(ctx, CreateInput{Name: "Bruno", AvatarID: avatar})
	require.NoError(t, err)
	sa, err := s.Select(ctx, pa.ID, "", "tv", "mobile")
	require.NoError(t, err)
	sb, err := s.Select(ctx, pb.ID, "", "web", "web")
	require.NoError(t, err)

	tagged := map[string]int64{}
	e := echo.New()
	mw := Middleware(s, s.Lane(), MiddlewareConfig{
		ClientID:  func(c echo.Context) string { return c.Request().Header.Get("X-Test-Client") },
		OnProfile: func(clientID string, profileID int64) { tagged[clientID] = profileID },
	})
	ok := func(c echo.Context) error { return c.String(200, "ok") }
	v1 := e.Group("/api/v1", mw)
	v1.POST("/torrentstream/start", ok)
	v1.GET("/anilist/collection", ok)

	as := func(token string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set(HeaderName, token) }
	}
	assert.Equal(t, 200, do(e, "POST", "/api/v1/torrentstream/start", "tv", as(sa.ProfileToken)).Code)
	assert.Equal(t, pa.ID, s.Lane().OwnerID())
	rec := do(e, "POST", "/api/v1/torrentstream/start", "web", as(sb.ProfileToken))
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "PLAYBACK_BUSY")
	assert.Equal(t, pa.ID, s.Lane().OwnerID())
	// Other routes aren't affected.
	assert.Equal(t, 200, do(e, "GET", "/api/v1/anilist/collection", "web", as(sb.ProfileToken)).Code)
	assert.Equal(t, map[string]int64{"tv": pa.ID, "web": pb.ID}, tagged)
	// A client without profile can't take over either.
	assert.Equal(t, http.StatusConflict, do(e, "POST", "/api/v1/torrentstream/start", "anon", nil).Code)
	// Phase 2: debrid starts and manual tracking take a slot in their handlers
	// (direct = viewer session, relayed = this lane), not in the middleware.
	v1.POST("/debrid/stream/start", ok)
	v1.POST("/playback-manager/manual-tracking/start", ok)
	assert.Equal(t, 200, do(e, "POST", "/api/v1/debrid/stream/start", "web", as(sb.ProfileToken)).Code)
	assert.Equal(t, 200, do(e, "POST", "/api/v1/playback-manager/manual-tracking/start", "web", as(sb.ProfileToken)).Code)
	assert.Equal(t, pa.ID, s.Lane().OwnerID())
}

// #376 review: the public check uses the matched route, never the decoded URL path. Echo routes
// on the raw path, so "/api/v1/directstream%2F..%2Fanilist/collection"-like tricks could make the
// decoded path look like a public stream prefix while another route is served. Here the decoded
// path is set to a public prefix by hand while the private route matches.
func TestPublicRoutesFollowTheMatchedRoute(t *testing.T) {
	s, _ := newTestService(t)
	_, err := s.Create(context.Background(), CreateInput{Name: "Ana", AvatarID: avatar})
	require.NoError(t, err)
	s.SetEnforced(true)
	e := newTestEcho(s)
	rec := do(e, "GET", "/api/v1/anilist/collection", "c1", func(r *http.Request) {
		r.URL.RawPath = "/api/v1/anilist/collection"
		r.URL.Path = "/api/v1/directstream/stream/../../anilist/collection"
	})
	assert.NotEqual(t, 200, rec.Code, "a private route stays private")
	rec = do(e, "GET", "/api/v1/directstream/stream", "c1", nil)
	assert.Equal(t, 200, rec.Code, "a public route still is")
}
