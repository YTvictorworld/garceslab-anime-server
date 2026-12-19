package host

// Characterization test of the extension routes (/api/v1/extensions/..., refactor step S-18b):
// the answers the web gets, recorded on main before the routes and the extension repository move
// into the extensions module. It runs the real composition (core.NewApp with run.go's options,
// newModuleSet and the legacy route setup), with three extensions installed before startup: a
// working torrent provider with a user config, a torrent provider whose code doesn't load and a
// plugin whose permissions aren't granted yet. It walks the lists, the payload, the user config,
// the plugin settings, disabling and enabling, editing the code, uninstalling, the plugin
// permission grant (with its challenge over the websocket) and the access checks. Regenerate the
// golden file only on purpose:
//
//	go test ./internal/host -run TestCharacterizationExtensionRoutes -update-golden

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"seanime/internal/core"
	"seanime/internal/handlers"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

const charTorrentProviderPayload = `
class Provider {
  async search() { return [] }
  async smartSearch() { return [] }
  async getTorrentInfoHash(torrent) { return torrent.infoHash || "" }
  async getTorrentMagnetLink() { return "" }
  async getLatest() { return [] }
  getSettings() {
    return { canSmartSearch: false, smartSearchFilters: [], supportsAdult: false, type: "main" }
  }
}
`

// charExtensions are the extension files installed before startup.
func charExtensions() []map[string]any {
	return []map[string]any{
		{
			"id": "char-torrent", "name": "Char Torrent", "version": "1.0.0",
			"manifestURI": "http://127.0.0.1:1/char-torrent.json", "language": "javascript",
			"type": "anime-torrent-provider", "description": "A working provider", "author": "Test",
			"lang": "en", "payload": charTorrentProviderPayload,
			"userConfig": map[string]any{
				"version": 1, "requiresConfig": false,
				"fields": []map[string]any{{"type": "text", "name": "quality", "label": "Quality", "default": "1080p"}},
			},
		},
		{
			"id": "char-broken", "name": "Char Broken", "version": "0.1.0",
			"manifestURI": "http://127.0.0.1:1/char-broken.json", "language": "javascript",
			"type": "anime-torrent-provider", "description": "Code that doesn't load", "author": "Test",
			"lang": "en", "payload": "this is not javascript (",
		},
		{
			"id": "char-plugin", "name": "Char Plugin", "version": "1.0.0",
			"manifestURI": "http://127.0.0.1:1/char-plugin.json", "language": "javascript",
			"type": "plugin", "description": "A plugin", "author": "Test", "lang": "en",
			"payload": "function init() {}",
			"plugin":  map[string]any{"version": "1", "permissions": map[string]any{"scopes": []string{"storage"}}},
		},
	}
}

func TestCharacterizationExtensionRoutes(t *testing.T) {
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)
	extDir := filepath.Join(dataDir, "extensions")
	require.NoError(t, os.MkdirAll(extDir, 0o755))
	for _, ext := range charExtensions() {
		raw, err := json.Marshal(ext)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(extDir, ext["id"].(string)+".json"), raw, 0o600))
	}

	app := core.NewApp(appConfigOptions(core.SeanimeFlags{DataDir: dataDir}, nil), nil)
	t.Cleanup(app.Cleanup)
	require.Equal(t, extDir, app.Config.Extensions.Dir)

	set := newModuleSet(app)
	t.Cleanup(func() { _ = set.stop() })
	e := echo.New()
	e.JSONSerializer = &core.CustomJSONSerializer{}
	handlers.InitRoutesWithModules(app, e, set.routeSetup())
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)

	r := &extCharRecorder{t: t, srv: srv, e: e, dataDir: dataDir}
	r.headers = r.clientHeaders()

	// The routes under /api/v1/extensions.
	var routes []string
	for _, route := range e.Routes() {
		if strings.HasPrefix(route.Path, "/api/v1/extensions") {
			routes = append(routes, route.Method+" "+route.Path)
		}
	}
	sort.Strings(routes)
	routes = compactStrings(routes)
	fmt.Fprintf(&r.out, "routes:\n  %s\n\n", strings.Join(routes, "\n  "))

	// Startup loads the custom sources first, then the other extensions in the background: wait
	// until the three files are read (one loaded, two invalid).
	require.Eventually(t, func() bool {
		_, body := r.raw(http.MethodPost, "/api/v1/extensions/all", map[string]any{"withUpdates": false})
		var answer struct {
			Data struct {
				Extensions        []any `json:"extensions"`
				InvalidExtensions []any `json:"invalidExtensions"`
			} `json:"data"`
		}
		return json.Unmarshal(body, &answer) == nil && len(answer.Data.Extensions) == 1 && len(answer.Data.InvalidExtensions) == 2
	}, 30*time.Second, 50*time.Millisecond, "the extensions never loaded")

	// The update check starts after the first load: its manifest URIs point at a closed port,
	// so it finds no update. Wait for it, so the answers don't depend on its timing.
	require.Eventually(t, func() bool {
		_, body := r.raw(http.MethodGet, "/api/v1/extensions/updates", nil)
		return strings.TrimSpace(string(body)) == `{"data":null}`
	}, 30*time.Second, 50*time.Millisecond, "the update check never finished")

	all := func() { r.do(http.MethodPost, "/api/v1/extensions/all", map[string]any{"withUpdates": false}) }

	// The lists and the payloads.
	all()
	for _, path := range []string{
		"/api/v1/extensions/list",
		"/api/v1/extensions/list/development",
		"/api/v1/extensions/list/manga-provider",
		"/api/v1/extensions/list/onlinestream-provider",
		"/api/v1/extensions/list/anime-torrent-provider",
		"/api/v1/extensions/list/anime-entry-episode-tabs",
		"/api/v1/extensions/list/custom-source",
		"/api/v1/extensions/updates",
		"/api/v1/extensions/payload/char-torrent",
		"/api/v1/extensions/payload/missing",
	} {
		r.do(http.MethodGet, path, nil)
	}

	// The user config: the definition with its default, a save (which reloads the extension), and
	// the saved values; an unknown extension.
	r.do(http.MethodGet, "/api/v1/extensions/user-config/char-torrent", nil)
	r.do(http.MethodPost, "/api/v1/extensions/user-config", map[string]any{"id": "char-torrent", "version": 1, "values": map[string]string{"quality": "720p"}})
	r.do(http.MethodGet, "/api/v1/extensions/user-config/char-torrent", nil)
	r.do(http.MethodGet, "/api/v1/extensions/user-config/missing", nil)

	// The plugin settings and the pinned trays.
	r.do(http.MethodGet, "/api/v1/extensions/plugin-settings", nil)
	r.do(http.MethodPost, "/api/v1/extensions/plugin-settings/pinned-trays", map[string]any{"pinnedTrayPluginIds": []string{"char-plugin"}})
	r.do(http.MethodGet, "/api/v1/extensions/plugin-settings", nil)

	// Disabling and enabling an extension.
	r.do(http.MethodPost, "/api/v1/extensions/external/disabled", map[string]any{"id": "char-torrent", "disabled": true})
	all()
	r.do(http.MethodGet, "/api/v1/extensions/list/anime-torrent-provider", nil)
	r.do(http.MethodPost, "/api/v1/extensions/external/disabled", map[string]any{"id": "char-torrent", "disabled": false})
	all()

	// Reloading one extension (the route is registered twice; the second handler, the one with an
	// id, is the one that answers).
	r.do(http.MethodPost, "/api/v1/extensions/external/reload", map[string]any{"id": "char-torrent"})
	all()

	// Editing the code of an extension.
	r.do(http.MethodPost, "/api/v1/extensions/external/edit-payload", map[string]any{"id": "char-torrent", "payload": charTorrentProviderPayload + "\n// edited\n"})
	r.do(http.MethodGet, "/api/v1/extensions/payload/char-torrent", nil)
	r.do(http.MethodPost, "/api/v1/extensions/external/edit-payload", map[string]any{"id": "missing", "payload": "x"})

	// Uninstalling the broken extension, and an unknown one.
	r.do(http.MethodPost, "/api/v1/extensions/external/uninstall", map[string]any{"id": "char-broken"})
	r.do(http.MethodPost, "/api/v1/extensions/external/uninstall", map[string]any{"id": "missing"})
	all()

	// The plugin permission grant: the first call sends a challenge to the client's websocket and
	// answers false; answering it with the code grants the permissions, which loads the plugin. A
	// wrong code uses the challenge up; a malformed answer, an unknown challenge and a code issued
	// for another extension fail. (The challenge ids and codes are random: the golden file has
	// placeholders.)
	ws := r.connectEvents()
	grant := func(id, answer string) {
		r.do(http.MethodPost, "/api/v1/extensions/plugin-permissions/grant", map[string]any{"id": id, "clientId": answer})
	}
	challenge := func(id string) (string, string) {
		grant(id, "")
		payload := ws.waitFor(t, "grant-plugin-permission-check")
		extID, rest, ok := strings.Cut(payload, "$$$")
		require.True(t, ok, payload)
		challengeID, code, ok := strings.Cut(rest, ":")
		require.True(t, ok, payload)
		r.redact(challengeID, "<CHALLENGE>")
		r.redact(code, "<CODE>")
		fmt.Fprintf(&r.out, "websocket grant-plugin-permission-check: extension %q, challenge id of %d characters, code of %d characters\n\n", extID, len(challengeID), len(code))
		return challengeID, code
	}
	challengeID, _ := challenge("char-plugin")
	grant("char-plugin", "CODE:"+challengeID+":wrong")
	challengeID, code := challenge("char-plugin")
	grant("char-plugin", "CODE:"+challengeID+":"+code)
	grant("char-plugin", "CODE:"+challengeID+":"+code)
	grant("char-plugin", "CODE:nocolon")
	grant("char-plugin", "CODE:unknown:code")
	challengeID, code = challenge("char-plugin")
	grant("char-torrent", "CODE:"+challengeID+":"+code)
	// The plugin is granted and loaded now.
	require.Eventually(t, func() bool {
		_, body := r.raw(http.MethodPost, "/api/v1/extensions/all", map[string]any{"withUpdates": false})
		return strings.Count(string(body), `"plugin_permissions_not_granted"`) == 0
	}, 10*time.Second, 20*time.Millisecond, "the plugin never loaded")
	r.do(http.MethodGet, "/api/v1/extensions/plugin-settings", nil)
	all()
	r.do(http.MethodGet, "/api/v1/extensions/list", nil)

	// Requests that fail before any network access: a manifest URI without a scheme, and a
	// marketplace on the loopback address (refused by the outbound URL check).
	r.do(http.MethodPost, "/api/v1/extensions/external/fetch", map[string]any{"manifestUri": "not-a-url"})
	r.do(http.MethodGet, "/api/v1/extensions/marketplace?marketplace="+url.PathEscape("http://127.0.0.1:1/market.json"), nil)

	// The privileged routes refuse a request from another machine with a foreign origin (no
	// server password); a read-only route doesn't check.
	for _, path := range []string{
		"/api/v1/extensions/external/install",
		"/api/v1/extensions/external/install-repository",
		"/api/v1/extensions/external/uninstall",
		"/api/v1/extensions/external/edit-payload",
		"/api/v1/extensions/external/reload",
		"/api/v1/extensions/external/disabled",
		"/api/v1/extensions/external/fetch",
		"/api/v1/extensions/plugin-permissions/grant",
	} {
		r.foreign(http.MethodPost, path, map[string]any{"id": "char-torrent"})
	}
	r.foreign(http.MethodGet, "/api/v1/extensions/list", nil)

	checkGolden(t, filepath.Join("testdata", "extensions_routes.golden"), r.out.Bytes())
}

func compactStrings(in []string) []string {
	var out []string
	for i, s := range in {
		if i == 0 || s != in[i-1] {
			out = append(out, s)
		}
	}
	return out
}

func checkGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *updateGolden {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), string(got))
}

// extCharRecorder makes the requests and writes each answer, normalized, to out.
type extCharRecorder struct {
	t       *testing.T
	srv     *httptest.Server
	e       *echo.Echo
	dataDir string
	headers http.Header
	out     bytes.Buffer
	// redactions replace random values (old, new pairs) in what is written.
	redactions []string
}

func (r *extCharRecorder) redact(value, placeholder string) {
	r.redactions = append(r.redactions, value, placeholder)
}

func (r *extCharRecorder) clientHeaders() http.Header {
	r.t.Helper()
	resp, err := http.Get(r.srv.URL + "/api/v1/status")
	require.NoError(r.t, err)
	_ = resp.Body.Close()
	h := http.Header{}
	for _, name := range []string{"X-Seanime-Client-Id", "X-Seanime-Client-Id-Proof"} {
		v := resp.Header.Get(name)
		require.NotEmpty(r.t, v, name)
		h.Set(name, v)
	}
	return h
}

func (r *extCharRecorder) raw(method, path string, body any) (int, []byte) {
	r.t.Helper()
	var rdr io.Reader = http.NoBody
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(r.t, err)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, r.srv.URL+path, rdr)
	require.NoError(r.t, err)
	for k, v := range r.headers {
		req.Header[k] = v
	}
	// The web page of this server: a trusted local origin for the privileged routes.
	req.Header.Set("Origin", r.srv.URL)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(r.t, err)
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	require.NoError(r.t, err)
	return resp.StatusCode, out
}

func (r *extCharRecorder) do(method, path string, body any) {
	r.t.Helper()
	code, out := r.raw(method, path, body)
	r.write(method+" "+path, body, code, out)
}

// foreign sends the request as another machine of the network would, from a page of another site.
func (r *extCharRecorder) foreign(method, path string, body any) {
	r.t.Helper()
	var rdr io.Reader = http.NoBody
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(r.t, err)
		rdr = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, "http://192.168.1.10:43211"+path, rdr)
	req.RemoteAddr = "192.168.1.20:51111"
	req.Header.Set("Origin", "https://evil.example")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	r.e.ServeHTTP(rec, req)
	r.write(method+" "+path+" (from another machine, foreign origin)", body, rec.Code, rec.Body.Bytes())
}

func (r *extCharRecorder) write(what string, body any, code int, out []byte) {
	if body != nil {
		b, _ := json.Marshal(body)
		if len(b) > 200 {
			b = append(b[:200], []byte("…")...)
		}
		what += " " + string(b)
	}
	text := fmt.Sprintf("%s -> %d %s\n%s\n\n", what, code, http.StatusText(code), r.normalize(out))
	if len(r.redactions) > 0 {
		text = strings.NewReplacer(r.redactions...).Replace(text)
	}
	r.out.WriteString(text)
}

// normalize indents the JSON answer, replaces the temporary data folder, and sorts the extension
// lists by id (the extension bank is a map, so their order varies).
func (r *extCharRecorder) normalize(out []byte) string {
	s := strings.ReplaceAll(string(out), r.dataDir, "<DATA>")
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return s
	}
	sortByID(v)
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return s
	}
	return string(b)
}

func sortByID(v any) {
	switch x := v.(type) {
	case map[string]any:
		for _, child := range x {
			sortByID(child)
		}
	case []any:
		for _, child := range x {
			sortByID(child)
		}
		sort.SliceStable(x, func(i, j int) bool { return idOf(x[i]) < idOf(x[j]) })
	}
}

func idOf(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	if id, ok := m["id"].(string); ok {
		return id
	}
	if id, ok := m["extensionID"].(string); ok {
		return id
	}
	if ext, ok := m["extension"].(map[string]any); ok {
		id, _ := ext["id"].(string)
		return id
	}
	return ""
}

// extEventsClient is a websocket client of /events with the recorder's client identity.
type extEventsClient struct {
	mu     sync.Mutex
	events []struct{ Type, Payload string }
}

func (r *extCharRecorder) connectEvents() *extEventsClient {
	r.t.Helper()
	wsURL := "ws" + strings.TrimPrefix(r.srv.URL, "http") + "/events?platform=web"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, r.headers)
	require.NoError(r.t, err)
	r.t.Cleanup(func() { _ = conn.Close() })
	c := &extEventsClient{}
	go func() {
		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var ev struct {
				Type    string          `json:"type"`
				Payload json.RawMessage `json:"payload"`
			}
			if json.Unmarshal(msg, &ev) != nil {
				continue
			}
			var payload string
			if json.Unmarshal(ev.Payload, &payload) != nil {
				payload = string(ev.Payload)
			}
			c.mu.Lock()
			c.events = append(c.events, struct{ Type, Payload string }{ev.Type, payload})
			c.mu.Unlock()
		}
	}()
	// The dial returns after the upgrade, but the server registers the connection (and only then
	// sends it the client identity) a moment later: wait for it, or an event sent to this client
	// right away could be lost.
	_ = c.waitFor(r.t, "client-identity")
	return c
}

// waitFor waits for the next event of type typ and returns its payload.
func (c *extEventsClient) waitFor(t *testing.T, typ string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		c.mu.Lock()
		for i, ev := range c.events {
			if ev.Type == typ {
				c.events = append(c.events[:i:i], c.events[i+1:]...)
				c.mu.Unlock()
				return ev.Payload
			}
		}
		c.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatalf("no %q event over the websocket", typ)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
