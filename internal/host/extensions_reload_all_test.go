package host

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"seanime/internal/core"
	"seanime/internal/handlers"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

// What the web calls to reload extensions (seanime-web/src/api/generated/endpoints.ts, used by
// useReloadExternalExtensions and useReloadExternalExtension in extensions.hooks.ts): both are a
// POST to the same path; "reload all" sends no body, "reload one" sends {"id"}. The fix for #291
// keeps these names and the path, so this pins them.
func TestWebReloadEndpointsShareOnePath(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "seanime-web", "src", "api", "generated", "endpoints.ts"))
	require.NoError(t, err)
	for _, name := range []string{"ReloadExternalExtensions", "ReloadExternalExtension"} {
		re := regexp.MustCompile(`(?s)\b` + name + `: \{\s*key: "[^"]+",\s*methods: \["POST"\],\s*endpoint: "/api/v1/extensions/external/reload",`)
		require.True(t, re.Match(raw), "%s is no longer POST /api/v1/extensions/external/reload", name)
	}
}

// "Reload all" over HTTP must reload every extension (#291). /api/v1/extensions/external/reload was
// registered twice and the second handler (reload one extension, by id) always answered: the web's
// "reload all" (no body) reloaded the extension with an empty id, which doesn't exist, so nothing
// changed. Here an extension is added to the folder after startup and a broken one is fixed: only
// a real reload of every extension loads both.
func TestReloadAllExtensionsOverHTTP(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)
	extDir := filepath.Join(dataDir, "extensions")
	require.NoError(t, os.MkdirAll(extDir, 0o755))
	writeExt := func(ext map[string]any) {
		raw, err := json.Marshal(ext)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(extDir, ext["id"].(string)+".json"), raw, 0o600))
	}
	exts := charExtensions()
	torrent, broken := exts[0], exts[1]
	writeExt(torrent)
	writeExt(broken)

	app := core.NewApp(appConfigOptions(core.SeanimeFlags{DataDir: dataDir}, nil), nil)
	t.Cleanup(app.Cleanup)
	set := newModuleSet(app)
	t.Cleanup(func() { _ = set.stop() })
	e := echo.New()
	e.JSONSerializer = &core.CustomJSONSerializer{}
	handlers.InitRoutesWithModules(app, e, set.routeSetup())
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)
	r := &extCharRecorder{t: t, srv: srv, e: e, dataDir: dataDir}
	r.headers = r.clientHeaders()

	providers := func() string {
		code, body := r.raw(http.MethodGet, "/api/v1/extensions/list/anime-torrent-provider", nil)
		require.Equal(t, http.StatusOK, code, string(body))
		return string(body)
	}
	require.Eventually(t, func() bool { return strings.Contains(providers(), `"char-torrent"`) },
		10*time.Second, 20*time.Millisecond, "the installed provider never loaded")
	require.NotContains(t, providers(), `"char-broken"`)

	// After startup: a new extension in the folder, and the broken one fixed.
	added := charExtensions()[0]
	added["id"], added["name"] = "char-added", "Char Added"
	writeExt(added)
	broken["payload"] = charTorrentProviderPayload
	writeExt(broken)

	// Reloading one extension (the web's ReloadExternalExtension) still reloads only that one.
	code, body := r.raw(http.MethodPost, "/api/v1/extensions/external/reload", map[string]any{"id": "char-torrent"})
	require.Equal(t, http.StatusOK, code, string(body))
	require.JSONEq(t, `{"data":true}`, string(body))
	list := providers()
	require.Contains(t, list, `"char-torrent"`)
	require.NotContains(t, list, `"char-added"`)

	// "Reload all", as the web sends it: a POST without a body.
	code, body = r.raw(http.MethodPost, "/api/v1/extensions/external/reload", nil)
	require.Equal(t, http.StatusOK, code, string(body))
	require.JSONEq(t, `{"data":true}`, string(body))
	require.Eventually(t, func() bool {
		list := providers()
		return strings.Contains(list, `"char-torrent"`) && strings.Contains(list, `"char-added"`) && strings.Contains(list, `"char-broken"`)
	}, 10*time.Second, 50*time.Millisecond, "reload all did not reload every extension")

	// It is still a privileged route.
	r.foreign(http.MethodPost, "/api/v1/extensions/external/reload", nil)
	require.Contains(t, r.out.String(), "-> 403 ")
}
