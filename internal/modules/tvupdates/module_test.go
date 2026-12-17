package tvupdates

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
