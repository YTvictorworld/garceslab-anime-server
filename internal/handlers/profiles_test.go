package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/database/db"
	"seanime/internal/database/db_bridge"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/library"
	lists "seanime/internal/modules/library/contracts/lists"
	"seanime/internal/modules/playback/application/manualtracking"
	"seanime/internal/modules/playback/application/viewersessions"
	playback "seanime/internal/modules/playback/contracts"
	playbackwebapi "seanime/internal/modules/playback/webapi"
	profilesmodule "seanime/internal/modules/profiles"
	profiles "seanime/internal/modules/profiles/contracts"
	profilessqlite "seanime/internal/modules/profiles/infrastructure/sqlite"
	"seanime/internal/modules/system/contracts/features"
	"seanime/internal/player"
	"seanime/internal/profiles/store"
	"seanime/internal/releases/localfile"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type profilesTestEnv struct {
	t     *testing.T
	e     *echo.Echo
	app   *core.App
	svc   *profilessqlite.Service
	proof map[string]string
	// mod is the profiles module, built as internal/host builds it (openTestProfiles).
	mod *profilesmodule.Module
	// importSources replaces the AniList readers of the AniList import (nil: the real ones).
	importSources func() lists.AnilistSources
	// extra are module routes a test mounts besides the profiles and library modules'.
	extra []func(v1 *echo.Group)
	// viewerSessions is the playback module's side of the viewer sessions, with the ports
	// internal/host gives it (the app's registry, lane, debrid client and torrent search).
	viewerSessions *viewersessions.Service
}

// installViewerSessions connects the viewer sessions to the lane and to the app's debrid client,
// as core's InstallProfilesRuntime does through the playback module (refactor step S-15 (d)).
func (env *profilesTestEnv) installViewerSessions() {
	env.sessions().Install()
}

// sessions returns the env's viewer sessions service (one per env, like the module's).
func (env *profilesTestEnv) sessions() *viewersessions.Service {
	if env.viewerSessions == nil {
		app := env.app
		env.viewerSessions = viewersessions.New(viewersessions.Ports{
			Viewers: app.ViewerSessions,
			Lane: func() profiles.PlaybackLane {
				if app.ProfilesRuntime == nil {
					return nil
				}
				return app.ProfilesRuntime.Lane
			},
			Streams: func() playback.Streams {
				if app.DebridClientRepository == nil {
					return nil
				}
				return app.DebridClientRepository
			},
			ResolveMagnet: func(t *hibiketorrent.AnimeTorrent) (string, error) {
				return app.TorrentRepository.ResolveMagnetLink(t)
			},
			Logger: app.Logger,
		})
		// Like the playback module's Close: stop the registry's idle and disconnect checks.
		env.t.Cleanup(env.viewerSessions.Close)
	}
	return env.viewerSessions
}

// useFreshAuthFailureLimits starts the test with an empty failed-login rate limiter. The limiter
// is a package global keyed by client IP, and every test request comes from the same address, so
// without this the failed logins of earlier tests (or of earlier runs with -count=N) add up and
// a test that expects 401 gets 429 once there were 10 of them. The store is cleared under its
// own lock rather than replaced, so a request still in flight can't race with the reset.
func useFreshAuthFailureLimits(t *testing.T) {
	t.Helper()
	authFailureRateLimits.clearForTest()
	t.Cleanup(authFailureRateLimits.clearForTest)
}

func (s *rateLimitStore) clearForTest() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.windows = make(map[string]*rateLimitWindow)
}

func newProfilesTestEnv(t *testing.T) *profilesTestEnv {
	t.Helper()
	useFreshAuthFailureLimits(t)
	logger := zerolog.Nop()
	t.Setenv("TEST_ENV", "true")
	database, err := db.NewDatabase("", "seanime", &logger)
	require.NoError(t, err)
	ws := events.NewWSEventManager(&logger)
	parts := openTestProfiles(t, t.TempDir(), ws, &logger)

	app := &core.App{
		Config:               &core.Config{},
		Logger:               &logger,
		Database:             database,
		FeatureManager:       features.NewFeatureManager(&logger, nil, false),
		ClientIdentitySecret: "test-client-identity-secret",
		Profiles:             parts.Service,
		ProfilesParts:        parts,
		WSEventManager:       ws,
	}
	env := &profilesTestEnv{t: t, app: app, svc: parts.Service.(*profilessqlite.Service), mod: parts.Module.(*profilesmodule.Module), proof: map[string]string{}}
	env.mount()
	return env
}

// openTestProfiles opens profiles.db in dir and builds the profiles module on it, with ws as
// its websocket event manager, as internal/host's openProfiles does.
func openTestProfiles(t *testing.T, dir string, ws events.WSEventManagerInterface, logger *zerolog.Logger) *core.ProfilesParts {
	t.Helper()
	st, err := store.Open(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	m, err := profilesmodule.New(profilesmodule.Deps{Logger: logger, DB: st.Handle(), Events: ws})
	require.NoError(t, err)
	t.Cleanup(func() { _ = m.Stop(context.Background()) })
	return &core.ProfilesParts{
		Service: m.Service(), DB: st.Handle(), Lane: m.Lane(), Tags: m.Tags(), Viewers: m.Viewers(),
		Settings: m.Settings(), ProfileWS: m.ProfileWS, LaneWS: m.LaneWS(), Module: m, Close: st.Close,
	}
}

// mount rebuilds the test server as internal/host builds it: the legacy routes, the profiles
// module's middleware, its routes and the library module's, plus the test's extra module routes
// (InitRoutesWithModules: same /api/v1 group, same middleware).
func (env *profilesTestEnv) mount() {
	app := env.app
	profileLists := func() lists.Lists {
		if app.ProfilesRuntime == nil {
			return nil
		}
		return app.ProfilesRuntime.Router
	}
	refresh := func(ctx context.Context) { _, _ = app.RefreshAnimeCollectionCtx(ctx) }
	lib := library.New(library.Deps{Lists: profileLists, RefreshCollection: refresh})
	env.mod.SetPorts(profilesmodule.Ports{
		Lists:                   profileLists,
		RefreshCollection:       refresh,
		ServerAccountCollection: app.ServerAccountAnimeCollection,
		GlobalSettings:          func() (*models.Settings, error) { return app.Database.GetSettings() },
		ClientID:                RequestClientID,
		ClientPlatform:          RequestClientPlatform,
		TrustedHTTPS:            RequestUsesTrustedHTTPS,
		ImportSources: func() (lists.AnilistSources, bool) {
			if env.importSources == nil {
				return lists.AnilistSources{}, false
			}
			return env.importSources(), true
		},
	})
	env.e = echo.New()
	env.e.JSONSerializer = &core.CustomJSONSerializer{}
	// The playback module's routes (the per-device manual tracking, S-15 (c)), with the ports
	// internal/host gives them (host/legacy.go playbackPorts).
	playbackRoutes := playbackwebapi.NewHandler(manualtracking.New(manualtracking.Ports{
		Viewers: app.ViewerSessions,
		AnimeCollection: func(ctx context.Context) (*anilist.AnimeCollection, error) {
			return app.GetAnimeCollectionCtx(ctx, false)
		},
		Platform:          func() platform.Platform { return app.AnilistPlatformRef.Get() },
		RefreshCollection: refresh,
		OnPlaying:         app.OnDirectSessionPlaying,
	}), env.sessions(), playbackwebapi.Ports{
		ClientID:       RequestClientID,
		ClientPlatform: RequestClientPlatform,
		// The direct stream routes (S-15 (d)), on the app's players and checks, as host passes them.
		DirectStreams:             func() player.DirectStreams { return app.DirectStreamManager },
		VideoCore:                 func() player.VideoCore { return app.VideoCore },
		MediaConsumptionGuard:     MediaConsumptionGuard(app),
		MediaConsumptionDenied:    MediaConsumptionDenied(app),
		StrictFilesystemPathGuard: StrictFilesystemPathGuard(app),
		LocalFiles: func() ([]*localfile.LocalFile, error) {
			lfs, _, err := db_bridge.GetLocalFiles(app.Database)
			return lfs, err
		},
	})
	web := newTestWebModules(app)
	InitRoutesWithModules(app, env.e, web.setup(ModuleRoutes{
		V1: func(v1 *echo.Group) {
			web.routes(v1)
			lib.Routes(v1)
			env.mod.Routes(v1)
			playbackRoutes.Routes(v1)
			for _, mount := range env.extra {
				mount(v1)
			}
		},
		Root:     env.mod.RootRoutes,
		Profiles: env.mod.Middleware(RequestClientID, RequestClientPlatform, func() bool { return app.ProfilesRuntime != nil }),
	}))
}

// mountModules rebuilds the test server with a module's routes mounted under /api/v1 too, as
// internal/host mounts them.
func (env *profilesTestEnv) mountModules(mount func(v1 *echo.Group)) {
	env.extra = append(env.extra, mount)
	env.mount()
}

// call sends a request as a signed client (clientID != "") with an optional profile token.
func (env *profilesTestEnv) call(method, path, clientID, token string, body any) (int, map[string]any) {
	env.t.Helper()
	var rdr *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = strings.NewReader(string(b))
	} else {
		rdr = strings.NewReader("")
	}
	req := httptest.NewRequest(method, "http://127.0.0.1:43211"+path, rdr)
	req.RemoteAddr = "127.0.0.1:50000"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if clientID != "" {
		req.Header.Set(clientIdHeaderName, clientID)
		req.Header.Set(clientIdProofHeaderName, generateClientIdentityProof(env.app, clientID))
	}
	if token != "" {
		req.Header.Set(profiles.HeaderName, token)
	}
	rec := httptest.NewRecorder()
	env.e.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func dataMap(t *testing.T, res map[string]any) map[string]any {
	t.Helper()
	m, ok := res["data"].(map[string]any)
	require.True(t, ok, "response: %v", res)
	return m
}

func TestProfilesEndpointsFlow(t *testing.T) {
	env := newProfilesTestEnv(t)

	// First run: needsSetup, no current profile.
	code, res := env.call("GET", "/api/v1/status", "c1", "", nil)
	require.Equal(t, 200, code)
	st := dataMap(t, res)
	pst := st["profiles"].(map[string]any)
	assert.Equal(t, true, pst["enabled"])
	assert.Equal(t, true, pst["needsSetup"])
	assert.Equal(t, float64(3), pst["maxLanes"])
	assert.Nil(t, st["currentProfile"])

	// Avatars.
	code, res = env.call("GET", "/api/v1/avatars", "c1", "", nil)
	require.Equal(t, 200, code)
	cat := res["data"].([]any)
	require.NotEmpty(t, cat)
	first := cat[0].(map[string]any)
	avatarID := first["id"].(string)

	req := httptest.NewRequest("GET", "/profile-avatars/"+first["file"].(string), nil)
	rec := httptest.NewRecorder()
	env.e.ServeHTTP(rec, req)
	assert.Equal(t, 200, rec.Code)
	assert.Equal(t, "image/svg+xml", rec.Header().Get("Content-Type"))
	rec = httptest.NewRecorder()
	env.e.ServeHTTP(rec, httptest.NewRequest("GET", "/profile-avatars/nope.svg", nil))
	assert.Equal(t, 404, rec.Code)

	// Create.
	code, res = env.call("POST", "/api/v1/profiles", "c1", "", map[string]any{"name": "Ana", "avatarId": avatarID})
	require.Equal(t, 200, code, res)
	ana := dataMap(t, res)
	anaID := int64(ana["id"].(float64))
	assert.Equal(t, false, ana["hasPin"])
	assert.NotContains(t, ana, "pinHash")
	code, _ = env.call("POST", "/api/v1/profiles", "c1", "", map[string]any{"name": "ana", "avatarId": avatarID})
	assert.Equal(t, http.StatusConflict, code)
	code, _ = env.call("POST", "/api/v1/profiles", "c1", "", map[string]any{"name": "Bea", "avatarId": "nope"})
	assert.Equal(t, http.StatusBadRequest, code)

	// Select without PIN (no body).
	code, res = env.call("POST", "/api/v1/profiles/"+itoa(anaID)+"/select", "c1", "", nil)
	require.Equal(t, 200, code, res)
	sess := dataMap(t, res)
	token := sess["profileToken"].(string)
	assert.NotEmpty(t, token)
	assert.NotZero(t, sess["expiresAt"])

	// Status with the token.
	code, res = env.call("GET", "/api/v1/status", "c1", token, nil)
	require.Equal(t, 200, code)
	st = dataMap(t, res)
	assert.Equal(t, false, st["profiles"].(map[string]any)["needsSetup"])
	cur := st["currentProfile"].(map[string]any)
	assert.Equal(t, "Ana", cur["name"])

	// Same token from another client: not resolved.
	code, res = env.call("GET", "/api/v1/status", "c2", token, nil)
	require.Equal(t, 200, code)
	assert.Nil(t, dataMap(t, res)["currentProfile"])

	// PIN flow.
	code, _ = env.call("PUT", "/api/v1/profiles/"+itoa(anaID)+"/pin", "c1", token, map[string]any{"pin": "12"})
	assert.Equal(t, http.StatusBadRequest, code)
	code, _ = env.call("PUT", "/api/v1/profiles/"+itoa(anaID)+"/pin", "c1", token, map[string]any{"pin": "2468"})
	require.Equal(t, 200, code)
	code, res = env.call("GET", "/api/v1/status", "c1", token, nil)
	require.Equal(t, 200, code)
	assert.Nil(t, dataMap(t, res)["currentProfile"], "PIN change invalidates the session")
	code, res = env.call("POST", "/api/v1/profiles/"+itoa(anaID)+"/select", "c1", "", nil)
	assert.Equal(t, http.StatusForbidden, code)
	assert.Equal(t, "PROFILE_PIN_REQUIRED", res["error"])
	code, res = env.call("POST", "/api/v1/profiles/"+itoa(anaID)+"/select", "c1", "", map[string]any{"pin": "0000"})
	assert.Equal(t, http.StatusForbidden, code)
	assert.Equal(t, "PROFILE_WRONG_PIN", res["error"])
	code, res = env.call("POST", "/api/v1/profiles/"+itoa(anaID)+"/select", "c1", "", map[string]any{"pin": "2468"})
	require.Equal(t, 200, code)
	token = dataMap(t, res)["profileToken"].(string)

	// List, update, delete, restore.
	code, res = env.call("GET", "/api/v1/profiles", "c1", token, nil)
	require.Equal(t, 200, code)
	list := res["data"].([]any)
	require.Len(t, list, 1)
	assert.Equal(t, true, list[0].(map[string]any)["hasPin"])

	code, res = env.call("PATCH", "/api/v1/profiles/"+itoa(anaID), "c1", token, map[string]any{"name": "Ana María", "color": "#336699"})
	require.Equal(t, 200, code, res)
	assert.Equal(t, "Ana María", dataMap(t, res)["name"])

	code, _ = env.call("DELETE", "/api/v1/profiles/"+itoa(anaID), "c1", token, nil)
	require.Equal(t, 200, code)
	code, res = env.call("GET", "/api/v1/profiles?deleted=true", "c1", "", nil)
	require.Equal(t, 200, code)
	assert.Len(t, res["data"].([]any), 1)
	code, res = env.call("GET", "/api/v1/status", "c1", "", nil)
	assert.Equal(t, true, dataMap(t, res)["profiles"].(map[string]any)["needsSetup"])
	code, _ = env.call("POST", "/api/v1/profiles/"+itoa(anaID)+"/restore", "c1", "", nil)
	require.Equal(t, 200, code)
	code, _ = env.call("DELETE", "/api/v1/profiles/999", "c1", "", nil)
	assert.Equal(t, http.StatusNotFound, code)

	code, res = env.call("GET", "/api/v1/profiles/audit", "c1", "", nil)
	require.Equal(t, 200, code)
	assert.NotEmpty(t, res["data"])

	code, _ = env.call("POST", "/api/v1/profiles/logout", "c1", "", nil)
	assert.Equal(t, 200, code)
}

func TestProfilesSelectSetsHttpOnlyCookie(t *testing.T) {
	env := newProfilesTestEnv(t)
	p, err := env.svc.Create(t.Context(), profiles.CreateInput{Name: "Ana", AvatarID: "gl-lorelei-01"})
	require.NoError(t, err)

	req := httptest.NewRequest("POST", "http://127.0.0.1:43211/api/v1/profiles/"+itoa(p.ID)+"/select", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set(clientIdHeaderName, "c1")
	req.Header.Set(clientIdProofHeaderName, generateClientIdentityProof(env.app, "c1"))
	rec := httptest.NewRecorder()
	env.e.ServeHTTP(rec, req)
	require.Equal(t, 200, rec.Code)

	var cookie *http.Cookie
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == profiles.CookieName {
			cookie = ck
		}
	}
	require.NotNil(t, cookie)
	assert.True(t, cookie.HttpOnly)
	assert.True(t, cookie.Expires.IsZero(), "session cookie")

	// The cookie alone resolves the profile.
	req = httptest.NewRequest("GET", "http://127.0.0.1:43211/api/v1/status", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set(clientIdHeaderName, "c1")
	req.Header.Set(clientIdProofHeaderName, generateClientIdentityProof(env.app, "c1"))
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	env.e.ServeHTTP(rec, req)
	require.Equal(t, 200, rec.Code)
	assert.Contains(t, rec.Body.String(), `"currentProfile":{"id":`+itoa(p.ID))
}

func TestProfilesEnforcementFlag(t *testing.T) {
	env := newProfilesTestEnv(t)
	p, err := env.svc.Create(t.Context(), profiles.CreateInput{Name: "Ana", AvatarID: "gl-lorelei-01"})
	require.NoError(t, err)
	sess, err := env.svc.Select(t.Context(), p.ID, "", "c1", "")
	require.NoError(t, err)

	// Off (default): user-data routes keep working without a profile.
	code, res := env.call("GET", "/api/v1/theme", "c1", "", nil)
	assert.Equal(t, 200, code, res)

	env.svc.SetEnforced(true)
	code, res = env.call("GET", "/api/v1/theme", "c1", "", nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	assert.Equal(t, "PROFILE_REQUIRED", res["error"])
	code, _ = env.call("GET", "/api/v1/theme", "c1", sess.ProfileToken, nil)
	assert.Equal(t, 200, code)
	code, _ = env.call("GET", "/api/v1/theme", "c2", sess.ProfileToken, nil)
	assert.Equal(t, http.StatusUnauthorized, code, "token bound to c1")

	// Public routes still work without a profile.
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/v1/status"},
		{"GET", "/api/v1/profiles"},
		{"GET", "/api/v1/avatars"},
	} {
		code, res = env.call(r.method, r.path, "c2", "", nil)
		assert.Equal(t, 200, code, "%v %v", r, res)
	}
	code, _ = env.call("POST", "/api/v1/profiles/"+itoa(p.ID)+"/select", "c2", "", nil)
	assert.Equal(t, 200, code)
	// Management of existing profiles needs a profile when enforced.
	code, _ = env.call("DELETE", "/api/v1/profiles/"+itoa(p.ID), "c2", "", nil)
	assert.Equal(t, http.StatusUnauthorized, code)
}

func TestProfilesServerPasswordStaysFirst(t *testing.T) {
	env := newProfilesTestEnv(t)
	env.app.Config.Server.Password = "secret"
	env.app.ServerPasswordHash = "hash"
	// Rebuild routes so the auth middleware sees the password.
	env.e = echo.New()
	env.e.JSONSerializer = &core.CustomJSONSerializer{}
	env.mount()

	code, _ := env.call("GET", "/api/v1/profiles", "c1", "", nil)
	assert.Equal(t, http.StatusUnauthorized, code)
	code, _ = env.call("POST", "/api/v1/profiles", "c1", "", map[string]any{"name": "Ana", "avatarId": "gl-lorelei-01"})
	assert.Equal(t, http.StatusUnauthorized, code)
	needs, err := env.svc.NeedsSetup(t.Context())
	require.NoError(t, err)
	assert.True(t, needs)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
