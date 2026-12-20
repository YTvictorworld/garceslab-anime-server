package mobile

// Characterization test of every route's answer on the mobile server (refactor step S-19 (b),
// PLAN §8.6): the status and the shape of the answer of every /api route the mobile server
// mounts (newApp, then initRoutes), for one representative request from another machine of the
// home network: the path with its parameters filled in (":id" -> "1", "*" -> "x"), no body for
// GET and HEAD, a JSON body that doesn't parse ("{") for the other methods. It was recorded on
// main before the legacy route files moved into their modules; the answers must not change.
// The routes that reach the internet are left out (their answer depends on the network). The
// normal server's answers, in every access mode, are locked by
// internal/host's TestCharacterizationRouteResponses. Regenerate only on purpose:
//
//	go test ./mobile -run TestCharacterizationMobileRouteResponses -update-golden

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"seanime/internal/host"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// mobileNetworkRoutes reach the internet on a request with no body (as in internal/host's test),
// or take 30 seconds (the CPU profile).
var mobileNetworkRoutes = map[string]bool{
	"GET /api/v1/anilist/media-details/:id":          true,
	"GET /api/v1/anilist/studio-details/:id":         true,
	"GET /api/v1/anime/episode-collection/:id":       true,
	"GET /api/v1/changelog":                          true,
	"GET /api/v1/extensions/marketplace":             true,
	"GET /api/v1/internal/docs":                      true,
	"GET /api/v1/library/anime-entry/:id":            true,
	"GET /api/v1/manga/entry/:id":                    true,
	"GET /api/v1/manga/entry/:id/details":            true,
	"GET /api/v1/memory/cpu":                         true,
	"GET /api/v1/playlist/episodes/:id":              true,
	"GET /api/v1/videocore/insight/character/:malId": true,
}

func TestCharacterizationMobileRouteResponses(t *testing.T) {
	if testing.Short() {
		t.Skip("probes every route of the mobile server")
	}
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := newApp(dataDir, 0)
	t.Cleanup(app.Cleanup)
	e := host.NewMobileEchoApp(app, &WebFS)
	initRoutes(app, e)

	type route struct{ method, path string }
	seen := map[string]bool{}
	var routes []route
	for _, r := range e.Routes() {
		if !strings.HasPrefix(r.Path, "/api/") && r.Path != "/events" {
			continue
		}
		switch r.Method {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead:
		default:
			continue
		}
		if k := r.Method + " " + r.Path; !seen[k] {
			seen[k] = true
			routes = append(routes, route{r.Method, r.Path})
		}
	}
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].path != routes[j].path {
			return routes[i].path < routes[j].path
		}
		return routes[i].method < routes[j].method
	})

	var out bytes.Buffer
	fmt.Fprintf(&out, "== mobile server, open (%d routes), client lan\n", len(routes))
	for n, r := range routes {
		key := r.method + " " + r.path
		if mobileNetworkRoutes[key] {
			fmt.Fprintf(&out, "%s -> (reaches the network, not probed)\n", key)
			continue
		}
		parts := strings.Split(r.path, "/")
		for i, p := range parts {
			switch {
			case strings.HasPrefix(p, ":"):
				parts[i] = "1"
			case p == "*":
				parts[i] = "x"
			}
		}
		var req *http.Request
		if r.method != http.MethodGet && r.method != http.MethodHead {
			req = httptest.NewRequest(r.method, "http://192.168.1.10:43211"+strings.Join(parts, "/"), strings.NewReader("{"))
			req.Header.Set("Content-Type", "application/json")
		} else {
			req = httptest.NewRequest(r.method, "http://192.168.1.10:43211"+strings.Join(parts, "/"), nil)
		}
		// A new address for every request: the rate limits count per address.
		req.RemoteAddr = fmt.Sprintf("172.16.%d.%d:51111", n/250, 1+n%250)
		rec := httptest.NewRecorder()
		done := make(chan struct{})
		go func() {
			defer close(done)
			e.ServeHTTP(rec, req)
		}()
		select {
		case <-done:
			fmt.Fprintf(&out, "%s -> %s\n", key, mobileDescribe(rec, dataDir))
		case <-time.After(20 * time.Second):
			fmt.Fprintf(&out, "%s -> no answer within the timeout\n", key)
		}
	}

	path := filepath.Join("testdata", "mobile_route_responses.golden")
	if *updateGolden {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, out.Bytes(), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), out.String())
}

func mobileDescribe(rec *httptest.ResponseRecorder, dataDir string) string {
	ct := rec.Header().Get("Content-Type")
	if i := strings.Index(ct, ";"); i >= 0 {
		ct = ct[:i]
	}
	out := fmt.Sprintf("%d", rec.Code)
	if ct != "" {
		out += " " + ct
	}
	raw := rec.Body.Bytes()
	if len(bytes.TrimSpace(raw)) == 0 {
		return out + " (empty)"
	}
	var v any
	if err := json.Unmarshal([]byte(strings.ReplaceAll(string(raw), dataDir, "<DATA>")), &v); err != nil {
		return out + " (not JSON)"
	}
	return out + " " + mobileShape(v, 0)
}

// mobileShape is internal/host's shapeOf: keys and value types two levels deep, error messages
// in full.
func mobileShape(v any, depth int) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return "bool"
	case float64:
		return "number"
	case string:
		return "string"
	case []any:
		if len(x) == 0 {
			return "[]"
		}
		if depth >= 2 {
			return "[…]"
		}
		return "[" + mobileShape(x[0], depth+1) + "]"
	case map[string]any:
		if depth >= 2 {
			return "{…}"
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			if msg, ok := x[k].(string); ok && k == "error" && depth == 0 {
				parts = append(parts, fmt.Sprintf("error=%q", msg))
				continue
			}
			parts = append(parts, k+":"+mobileShape(x[k], depth+1))
		}
		return "{" + strings.Join(parts, " ") + "}"
	}
	return fmt.Sprintf("%T", v)
}
