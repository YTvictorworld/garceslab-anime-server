package host

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/events"
	"seanime/internal/handlers"
	"seanime/internal/modules/catalog/contracts/platform"
	"seanime/internal/modules/system/contracts/features"
	"seanime/internal/util"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// wiredServer is the server as run.go mounts it: newModuleSet(app).routeSetup() passed to the
// legacy route setup, with the profiles module core.NewApp would build (openProfiles).
type wiredServer struct {
	t *testing.T
	e *echo.Echo
}

func newWiredServer(t *testing.T) *wiredServer {
	t.Helper()
	logger := zerolog.Nop()
	t.Setenv("TEST_ENV", "true")
	database, err := db.NewDatabase("", "seanime", &logger)
	require.NoError(t, err)
	ws := events.NewWSEventManager(&logger)
	parts, err := openProfiles(t.TempDir(), ws, &logger)
	require.NoError(t, err)
	t.Cleanup(func() { _ = parts.Close() })

	app := &core.App{
		Config:               &core.Config{},
		Logger:               &logger,
		Database:             database,
		FeatureManager:       features.NewFeatureManager(&logger, nil, false),
		ClientIdentitySecret: "test-client-identity-secret",
		Profiles:             parts.Service,
		ProfilesParts:        parts,
		WSEventManager:       ws,
		AnilistPlatformRef:   util.NewRef[platform.Platform](nil),
	}
	app.Config.Data.AppDataDir = t.TempDir()

	set := newModuleSet(app)
	t.Cleanup(func() { _ = set.stop() })
	e := echo.New()
	e.JSONSerializer = &core.CustomJSONSerializer{}
	handlers.InitRoutesWithModules(app, e, set.routeSetup())
	return &wiredServer{t: t, e: e}
}

// call sends a request from loopback over scheme (http or https: httptest sets req.TLS for an
// https URL, which is how the server sees TLS it terminates itself).
func (s *wiredServer) call(scheme, method, path string, header http.Header, body any) *httptest.ResponseRecorder {
	s.t.Helper()
	var rdr *strings.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(s.t, err)
		rdr = strings.NewReader(string(b))
	} else {
		rdr = strings.NewReader("")
	}
	req := httptest.NewRequest(method, scheme+"://127.0.0.1:43211"+path, rdr)
	req.RemoteAddr = "127.0.0.1:50000"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	s.e.ServeHTTP(rec, req)
	return rec
}

// clientHeaders asks the server for a signed client id (the client identity middleware sends it
// back on every answer) and returns the headers a client sends with it.
func (s *wiredServer) clientHeaders() http.Header {
	s.t.Helper()
	rec := s.call("http", "GET", "/api/v1/status", nil, nil)
	require.Equal(s.t, http.StatusOK, rec.Code, rec.Body.String())
	h := http.Header{}
	for _, name := range []string{"X-Seanime-Client-Id", "X-Seanime-Client-Id-Proof"} {
		v := rec.Header().Get(name)
		require.NotEmpty(s.t, v, name)
		h.Set(name, v)
	}
	return h
}

func profileCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == "Seanime-Profile" {
			return c
		}
	}
	return nil
}

// The real host wiring (newModuleSet → set.profiles and profilesPorts → routeSetup → the legacy
// route setup) with profiles enforced: a profile-scoped route without a profile answers 401
// PROFILE_REQUIRED, select sets the HttpOnly Seanime-Profile cookie for the client id (the
// token then opens the route for that client), and the cookie is Secure only over trusted HTTPS.
// The handlers' golden tests mount a hand-copied wiring; this one fails if the host wiring loses
// the middleware or the ClientID/TrustedHTTPS ports.
func TestHostWiringRunsTheProfilesMiddlewareAndPorts(t *testing.T) {
	t.Setenv("SEANIME_PROFILES_ENFORCE", "true")
	s := newWiredServer(t)
	client := s.clientHeaders()

	// A profile-scoped route of the profiles module (the handler itself does not check the profile:
	// only the middleware does).
	rec := s.call("http", "GET", "/api/v1/profiles/audit", client, nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code, rec.Body.String())
	var res map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
	require.Equal(t, "PROFILE_REQUIRED", res["error"])

	rec = s.call("http", "POST", "/api/v1/profiles", client, map[string]any{"name": "Ana", "avatarId": "gl-lorelei-01"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var created struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	require.NotZero(t, created.Data.ID)
	selectPath := "/api/v1/profiles/" + strconv.FormatInt(created.Data.ID, 10) + "/select"

	// Plain HTTP: HttpOnly, not Secure; the token is bound to this client id.
	rec = s.call("http", "POST", selectPath, client, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	ck := profileCookie(rec)
	require.NotNil(t, ck, "no Seanime-Profile cookie")
	require.NotEmpty(t, ck.Value)
	require.True(t, ck.HttpOnly)
	require.False(t, ck.Secure, "Secure over plain HTTP")
	withProfile := client.Clone()
	withProfile.Set("Cookie", ck.Name+"="+ck.Value)
	rec = s.call("http", "GET", "/api/v1/profiles/audit", withProfile, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// Trusted HTTPS (TLS terminated by the server): Secure.
	rec = s.call("https", "POST", selectPath, client, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	ck = profileCookie(rec)
	require.NotNil(t, ck, "no Seanime-Profile cookie over HTTPS")
	require.True(t, ck.HttpOnly)
	require.True(t, ck.Secure, "not Secure over trusted HTTPS")
}
