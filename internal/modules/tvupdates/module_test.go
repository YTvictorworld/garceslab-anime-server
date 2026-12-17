package tvupdates

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"seanime/internal/modules/tvupdates/webapi"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

type fakePlayback struct{ tv, server string }

func (f fakePlayback) TVViewer() (string, bool)       { return f.tv, f.tv != "" }
func (f fakePlayback) ServerPlayback() (string, bool) { return f.server, f.server != "" }

func call(t *testing.T, m *Module, method, path string) (int, map[string]any) {
	t.Helper()
	e := echo.New()
	m.Routes(e.Group("/api/v1"))
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// The module gets the environment from host's Config, never from the environment itself.
func TestModuleTakesTheEnvironmentFromConfig(t *testing.T) {
	t.Setenv(EnvURL, "http://192.0.2.99:1") // ignored: host passes the Config
	m := New(Deps{Logger: zerolog.Nop(), DataDir: t.TempDir()})
	if m.Name() != "tvupdates" || m.Service().Configured() {
		t.Fatalf("name %q, configured %v", m.Name(), m.Service().Configured())
	}
	m = New(Deps{Logger: zerolog.Nop(), DataDir: t.TempDir(), Config: Config{URL: " http://192.0.2.10:8095 ", Token: "made-up"}})
	v := m.Service().View()
	if !v.Configured || v.URL != "http://192.0.2.10:8095" || !v.URLFromEnv || !v.TokenConfigured || !v.TokenFromEnv {
		t.Errorf("view = %+v", v)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// An install is refused while the playback port says someone may be watching.
func TestModuleRefusesAnInstallDuringPlayback(t *testing.T) {
	cfg := Config{URL: "http://192.0.2.10:8095", Token: "made-up"}
	for _, tc := range []struct {
		playback fakePlayback
		want     string
	}{
		{fakePlayback{tv: "Ana"}, "PLAYBACK_ACTIVE: Ana is watching on the TV"},
		{fakePlayback{server: "Guest"}, "PLAYBACK_ACTIVE: Guest is watching through the server"},
	} {
		m := New(Deps{Logger: zerolog.Nop(), DataDir: t.TempDir(), Config: cfg, Playback: tc.playback})
		code, out := call(t, m, http.MethodPost, "/api/v1/tv-updates/install")
		if code != http.StatusConflict || out["error"] != tc.want {
			t.Errorf("%+v: HTTP %d %v", tc.playback, code, out)
		}
	}
	// Without an updater: the status says so, without asking anyone.
	m := New(Deps{Logger: zerolog.Nop(), DataDir: t.TempDir()})
	code, out := call(t, m, http.MethodGet, "/api/v1/tv-updates/status")
	if code != http.StatusOK || out["data"].(map[string]any)["configured"] != false {
		t.Errorf("HTTP %d %v", code, out)
	}
}

// A handler without a service (nil, or a typed nil *Service in the interface) answers every
// endpoint as a service without settings instead of panicking: the status and the settings say
// "not configured", install and later 404 TV_UPDATER_NOT_CONFIGURED, a settings change 503.
func TestHandlerWithoutServiceAnswersInsteadOfPanicking(t *testing.T) {
	var typedNil *Service
	for name, h := range map[string]*webapi.Handler{
		"nil":       webapi.NewHandler(nil, nil),
		"typed nil": webapi.NewHandler(typedNil, fakePlayback{tv: "Ana"}),
	} {
		e := echo.New()
		h.Routes(e.Group("/api/v1"))
		for _, tc := range []struct {
			method, path string
			code         int
			body         string
		}{
			{http.MethodGet, "/api/v1/tv-updates/status", http.StatusOK, `{"data":{"configured":false}}`},
			{http.MethodPost, "/api/v1/tv-updates/install", http.StatusNotFound, `TV_UPDATER_NOT_CONFIGURED`},
			{http.MethodPost, "/api/v1/tv-updates/later", http.StatusNotFound, `TV_UPDATER_NOT_CONFIGURED`},
			{http.MethodGet, "/api/v1/tv-updates/settings", http.StatusOK, `"configured":false`},
			{http.MethodPatch, "/api/v1/tv-updates/settings", http.StatusServiceUnavailable, `TV updates are not available on this server`},
		} {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.body) {
				t.Errorf("%s: %s %s = %d %s, want %d containing %s", name, tc.method, tc.path, rec.Code, rec.Body.String(), tc.code, tc.body)
			}
		}
	}
}
