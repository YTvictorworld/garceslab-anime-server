package host

// Characterization test of every route's answer (refactor step S-19 (b), PLAN §8.6): the status
// and the shape of the answer of every route the normal server mounts, for a representative
// request, under the server's access modes. It was recorded on main before the legacy route
// files moved from internal/handlers into their modules; the answers must not change while they
// move. It runs the real composition (core.NewApp with run.go's options, the Echo app of
// core.NewEchoApp, the modules and the route setup).
//
// What each route gets:
//
//   - the path with every parameter filled in (":id" -> "1", "*" -> "x");
//   - GET and HEAD: no body; other methods: a JSON body that doesn't parse ("{"), so a route
//     answers before it changes anything, and the golden shows whether its access check runs
//     before or after it reads the body.
//
// Which client sends it (the access checks look at the address, the Host and the Origin):
//
//   - lan: another machine of the home network, no Origin (the TV app);
//   - foreign: the same machine with a page of another site as Origin;
//   - local: the server's own web page on the same machine (only the routes in
//     localProbeRoutes: the others would really act on this machine);
//   - public: a machine of the internet (a public address, the server's public address as Host,
//     no Origin);
//   - tailscale: a machine of the tailnet (a 100.64.0.0/10 address, the server's tailnet
//     address as Host, no Origin: the TV app over Tailscale);
//   - tailscale web page: the server's web page opened over Tailscale (its tailnet address as
//     Origin; the reading routes as for local);
//   - local, other methods: the local web page with every method but GET (the body doesn't
//     parse, so a route answers before it acts).
//
// The modes (a new server each): open (no password), password (a server password, the request
// has no token), strict (strict security mode), lockdown (every feature switched off, no
// password), lockdown+password (both: the password check must answer first), enforced profiles
// (a profile is required: the profile check runs after the password check and before the feature
// check), strict+password (strict mode with a server password, the request has the token). Separate
// sections lock the middleware order with one request each, the CORS and client identity headers,
// the rate limits of failed logins and websocket upgrades, and the extension routes with a body
// that parses (their extension management guard runs after they read the body).
//
// An answer is written as its status, its content type and the shape of its JSON (keys and value
// types, two levels deep; error messages in full, with the data folder replaced). Regenerate the
// golden file only on purpose:
//
//	go test ./internal/host -run TestCharacterizationRouteResponses -update-golden

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"seanime/internal/core"
	profiles "seanime/internal/modules/profiles/contracts"
	"seanime/internal/modules/system/contracts/features"
	"seanime/internal/security"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

const (
	charServerHost   = "192.168.1.10:43211"
	charLocalAddr    = "127.0.0.1:51111"
	charLocalHost    = "127.0.0.1:43211"
	charPassword     = "char-password"
	charForeignPage  = "https://evil.example"
	// The server's address as the internet and the tailnet see it.
	charPublicHost    = "203.0.113.5:43211"
	charTailscaleHost = "100.64.0.10:43211"
	charProbeTimeout = 20 * time.Second
)

// networkRoutes reach the internet (AniList, GitHub, the update server, MyAnimeList...) on a
// request with no body: the answer depends on the network, so only their access checks are
// recorded (the modes where they are refused before the handler runs).
//
// GET /api/v1/memory/cpu records a CPU profile for 30 seconds; it is left out the same way.
var networkRoutes = map[string]bool{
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

// charServers counts the servers of the test: each one's clients get their own addresses, so
// the rate limits (per client address, kept for the whole process) of one server's requests
// don't show in another's answers.
var charServers int

// localProbeRoutes are the routes the "local" client probes: reading routes whose handler only
// reads this test's data folder. Every route is probed from the lan and foreign clients.
func localProbe(method, path string) bool {
	if method != http.MethodGet {
		return false
	}
	switch {
	case strings.HasPrefix(path, "/api/v1/memory/"),
		strings.HasPrefix(path, "/api/v1/mediastream/"),
		strings.HasPrefix(path, "/api/v1/torrentstream/stream"),
		strings.HasPrefix(path, "/api/v1/directstream/"),
		strings.HasPrefix(path, "/api/v1/proxy"),
		strings.HasPrefix(path, "/api/v1/image-proxy"),
		path == "/events":
		return false
	}
	return true
}

type charRoute struct{ method, path string }

// charServer is one server of the test, built as startAppLoop builds it.
type charServer struct {
	t       *testing.T
	app     *core.App
	e       *echo.Echo
	dataDir string
	// lanAddr is the address of this server's lan and foreign clients.
	lanAddr string
}

func newCharServer(t *testing.T, configure func(app *core.App)) *charServer {
	t.Helper()
	t.Setenv("TEST_ENV", "true")
	dataDir := t.TempDir()
	t.Setenv("SEANIME_DATA_DIR", dataDir)
	t.Setenv("SEANIME_WORKING_DIR", dataDir)

	app := core.NewApp(appConfigOptions(core.SeanimeFlags{DataDir: dataDir}, nil), nil)
	t.Cleanup(app.Cleanup)
	if configure != nil {
		configure(app)
	}
	e := core.NewEchoApp(app, &embed.FS{})
	set := newModuleSet(app)
	t.Cleanup(func() { _ = set.stop() })
	initRoutes(app, e, set.routeSetup())
	charServers++
	lanAddr := fmt.Sprintf("192.168.%d.%d:51111", 1+charServers/200, 20+charServers%200)
	return &charServer{t: t, app: app, e: e, dataDir: dataDir, lanAddr: lanAddr}
}

func (s *charServer) routes() []charRoute {
	seen := map[string]bool{}
	var out []charRoute
	for _, r := range s.e.Routes() {
		// Echo lists a group's 404 catch-alls (method "echo_route_not_found") too.
		if !strings.HasPrefix(r.Path, "/api/") && r.Path != "/events" {
			continue
		}
		switch r.Method {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead:
		default:
			continue
		}
		k := r.Method + " " + r.Path
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, charRoute{r.Method, r.Path})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].path != out[j].path {
			return out[i].path < out[j].path
		}
		return out[i].method < out[j].method
	})
	return out
}

func fillPath(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		switch {
		case strings.HasPrefix(p, ":"):
			parts[i] = "1"
		case p == "*":
			parts[i] = "x"
		}
	}
	return strings.Join(parts, "/")
}

type charClient int

const (
	clientLan charClient = iota
	clientForeign
	clientLocal
	clientPublic
	clientTailscale
	clientTailscaleWeb
	clientLocalOther
)

func (c charClient) String() string {
	return [...]string{"lan", "foreign", "local", "public", "tailscale", "tailscale web page", "local, other methods"}[c]
}

// probes reports whether client sends route its request: the clients that pass the trusted
// local checks (local, tailscale web page) leave out the reading routes that would really act on
// this machine (localProbe); "local" probes only GET, "local, other methods" every other method.
func (c charClient) probes(method, path string) bool {
	switch c {
	case clientLocal:
		return localProbe(method, path)
	case clientLocalOther:
		if method == http.MethodHead {
			return localProbe(http.MethodGet, path)
		}
		return method != http.MethodGet
	case clientTailscaleWeb:
		if method == http.MethodGet || method == http.MethodHead {
			return localProbe(http.MethodGet, path)
		}
		return true
	}
	return true
}

type charAnswer struct {
	code    int
	header  http.Header
	body    []byte
	timeout bool
}

// serve sends one request through the whole Echo app (every middleware) and returns the answer.
func (s *charServer) serve(req *http.Request) charAnswer {
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.e.ServeHTTP(rec, req)
	}()
	select {
	case <-done:
		return charAnswer{code: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
	case <-time.After(charProbeTimeout):
		return charAnswer{timeout: true}
	}
}

func (s *charServer) request(client charClient, method, path string, body []byte, headers http.Header) *http.Request {
	host := charServerHost
	addr := s.lanAddr
	origin := ""
	switch client {
	case clientForeign:
		origin = charForeignPage
	case clientLocal, clientLocalOther:
		host = charLocalHost
		addr = charLocalAddr
		origin = "http://" + charLocalHost
	case clientPublic:
		host = charPublicHost
		addr = "198.51.100.20:51111"
	case clientTailscale:
		host = charTailscaleHost
		addr = "100.64.0.20:51111"
	case clientTailscaleWeb:
		host = charTailscaleHost
		addr = "100.64.0.20:51111"
		origin = "http://" + charTailscaleHost
	}
	var req *http.Request
	if body != nil {
		req = httptest.NewRequest(method, "http://"+host+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, "http://"+host+path, nil)
	}
	req.RemoteAddr = addr
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	for k, v := range headers {
		req.Header[k] = v
	}
	return req
}

// probe sends a route its representative request.
func (s *charServer) probe(client charClient, r charRoute, headers http.Header) charAnswer {
	var body []byte
	if r.method != http.MethodGet && r.method != http.MethodHead {
		body = []byte("{")
	}
	return s.serve(s.probeRequest(client, r, body, headers))
}

// probeRequest is a probe's request: a new client address for every probe but the local ones
// (the failed-login and websocket limits count per address, so earlier probes don't turn later
// answers into 429), in the client's own network.
func (s *charServer) probeRequest(client charClient, r charRoute, body []byte, headers http.Header) *http.Request {
	req := s.request(client, r.method, fillPath(r.path), body, headers)
	switch client {
	case clientLocal, clientLocalOther:
	case clientPublic:
		charPublicProbeAddrs++
		req.RemoteAddr = fmt.Sprintf("198.18.%d.%d:51111", charPublicProbeAddrs/250, 1+charPublicProbeAddrs%250)
	case clientTailscale, clientTailscaleWeb:
		charTailscaleProbeAddrs++
		req.RemoteAddr = fmt.Sprintf("100.65.%d.%d:51111", charTailscaleProbeAddrs/250, 1+charTailscaleProbeAddrs%250)
	default:
		charProbeAddrs++
		req.RemoteAddr = fmt.Sprintf("172.16.%d.%d:51111", charProbeAddrs/250, 1+charProbeAddrs%250)
	}
	return req
}

// charProbeAddrs, charPublicProbeAddrs and charTailscaleProbeAddrs count the probes of the lan
// and foreign, public and tailnet clients (their client addresses).
var charProbeAddrs, charPublicProbeAddrs, charTailscaleProbeAddrs int

// describe writes an answer: status, content type and the shape of the JSON.
func (s *charServer) describe(a charAnswer) string {
	if a.timeout {
		return "no answer within the timeout"
	}
	ct := a.header.Get("Content-Type")
	if i := strings.Index(ct, ";"); i >= 0 {
		ct = ct[:i]
	}
	out := fmt.Sprintf("%d", a.code)
	if ct != "" {
		out += " " + ct
	}
	body := strings.ReplaceAll(string(a.body), s.dataDir, "<DATA>")
	if len(bytes.TrimSpace(a.body)) == 0 {
		return out + " (empty)"
	}
	var v any
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		return out + fmt.Sprintf(" (not JSON, %s)", sizeClass(len(a.body)))
	}
	return out + " " + shapeOf(v, 0)
}

func sizeClass(n int) string {
	switch {
	case n < 64:
		return "under 64 bytes"
	case n < 4096:
		return "under 4 KiB"
	default:
		return "4 KiB or more"
	}
}

// shapeOf writes a JSON value's shape: objects with their keys (sorted) and the shape of each
// value, two levels deep; arrays as [shape of the first item]; error messages in full.
func shapeOf(v any, depth int) string {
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
		return "[" + shapeOf(x[0], depth+1) + "]"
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
			if k == "error" {
				if msg, ok := x[k].(string); ok && depth == 0 {
					parts = append(parts, fmt.Sprintf("error=%q", msg))
					continue
				}
			}
			parts = append(parts, k+":"+shapeOf(x[k], depth+1))
		}
		return "{" + strings.Join(parts, " ") + "}"
	}
	return fmt.Sprintf("%T", v)
}

// mode is one access mode of the server.
type charMode struct {
	name      string
	env       map[string]string
	configure func(app *core.App)
	// clients are the clients that probe every route in this mode.
	clients []charClient
	headers http.Header
	// skipNetwork leaves out the network routes (their handler runs in this mode).
	skipNetwork bool
	// strict runs the server in strict security mode.
	strict bool
}

func setPassword(app *core.App) {
	app.Config.Server.Password = charPassword
	app.ServerPasswordHash = "char-password-hash"
}

func lockDown(app *core.App) {
	app.FeatureManager = features.NewFeatureManager(app.Logger, nil, true)
}

func TestCharacterizationRouteResponses(t *testing.T) {
	if testing.Short() {
		t.Skip("probes every route of several servers")
	}
	var out bytes.Buffer

	modes := []charMode{
		{name: "open", clients: []charClient{clientLan, clientForeign, clientLocal, clientPublic, clientTailscale, clientTailscaleWeb, clientLocalOther}, skipNetwork: true},
		{name: "password", configure: setPassword, clients: []charClient{clientLan}},
		{name: "strict", strict: true, clients: []charClient{clientLan, clientForeign, clientPublic, clientTailscale, clientTailscaleWeb, clientLocalOther}, skipNetwork: true},
		// The owner's setup: strict mode with a password, the TV app and the web page over the
		// home network and Tailscale (the tailnet counts as local).
		{name: "strict+password", strict: true, configure: setPassword, headers: charTokenHeader(), clients: []charClient{clientLan, clientTailscale, clientTailscaleWeb}, skipNetwork: true},
		{name: "lockdown", configure: lockDown, clients: []charClient{clientLan}, skipNetwork: true},
		{name: "lockdown+password", configure: func(app *core.App) { lockDown(app); setPassword(app) }, clients: []charClient{clientLan}},
		{name: "enforced profiles", env: map[string]string{profiles.EnforceEnvVar: "true"}, clients: []charClient{clientLan}, skipNetwork: true},
	}

	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			for k, v := range m.env {
				t.Setenv(k, v)
			}
			if m.strict {
				setStrict(t)
			}
			s := newCharServer(t, m.configure)
			routes := s.routes()
			fmt.Fprintf(&out, "== mode %s (%d routes)\n", m.name, len(routes))
			for _, client := range m.clients {
				fmt.Fprintf(&out, "-- client %s\n", client)
				for _, r := range routes {
					key := r.method + " " + r.path
					if !client.probes(r.method, r.path) {
						continue
					}
					if networkRoutes[key] && m.skipNetwork {
						fmt.Fprintf(&out, "%s -> (reaches the network, not probed)\n", key)
						continue
					}
					a := s.probe(client, r, m.headers)
					fmt.Fprintf(&out, "%s -> %s\n", key, s.describe(a))
				}
			}
			out.WriteString("\n")
		})
	}

	t.Run("middleware order and headers", func(t *testing.T) {
		writeMiddlewareOrder(t, &out)
	})
	t.Run("rate limits", func(t *testing.T) {
		writeRateLimits(t, &out)
	})
	t.Run("extension routes with a body that parses", func(t *testing.T) {
		writeExtensionManagement(t, &out)
	})
	t.Run("stream starts with a body that parses", func(t *testing.T) {
		writeStreamStarts(t, &out)
	})

	checkGolden(t, filepath.Join("testdata", "route_responses.golden"), out.Bytes())
}

// charTokenHeader is the header of a client that sends the server password (setPassword's hash).
func charTokenHeader() http.Header {
	return http.Header{"X-Seanime-Token": []string{"char-password-hash"}}
}

// setStrict switches the server's security mode to strict for the rest of the test.
func setStrict(t *testing.T) {
	prev := strictModeName()
	security.SetSecureMode("strict")
	t.Cleanup(func() { security.SetSecureMode(prev) })
}

// writeExtensionManagement sends every extension route that changes something a JSON body that
// parses ("{}"), from the clients its extension management guard refuses while the earlier
// checks let them through: the guard runs after the route reads its body, so the probes of the
// modes above (a body that doesn't parse) never reach it. A client the guard lets through would
// really install or change extensions, so none is probed here (the routes without the guard,
// such as the extension list and the user config, answer these clients as anyone).
func writeExtensionManagement(t *testing.T, out *bytes.Buffer) {
	fmt.Fprintf(out, "== extension routes with a body that parses\n")
	probeAll := func(s *charServer, what string, client charClient, headers http.Header) {
		for _, r := range s.routes() {
			if !strings.HasPrefix(r.path, "/api/v1/extensions/") || r.method == http.MethodGet || r.method == http.MethodHead {
				continue
			}
			a := s.serve(s.probeRequest(client, r, []byte("{}"), headers))
			fmt.Fprintf(out, "%s: %s %s -> %s\n", what, r.method, r.path, s.describe(a))
		}
	}
	t.Run("open", func(t *testing.T) {
		s := newCharServer(t, nil)
		probeAll(s, "open, lan", clientLan, nil)
		probeAll(s, "open, tailscale", clientTailscale, nil)
	})
	t.Run("strict+password", func(t *testing.T) {
		setStrict(t)
		s := newCharServer(t, setPassword)
		probeAll(s, "strict+password, lan with the token", clientLan, charTokenHeader())
		probeAll(s, "strict+password, tailscale with the token", clientTailscale, charTokenHeader())
	})
	out.WriteString("\n")
}

// writeStreamStarts sends the torrent and debrid stream starts a body that parses, asking for the
// player played through the server ("nativeplayer": the browser's and the desktop app's), from
// the home network, the tailnet and the internet, on a server without a password (#373): the
// tailnet answers as the home network (the owner's own way in, #308, #352), and the internet is
// refused by the media access check. No torrent is given, so the starts fail right after their
// checks, before anything is downloaded.
func writeStreamStarts(t *testing.T, out *bytes.Buffer) {
	fmt.Fprintf(out, "== stream starts with a body that parses (nativeplayer, no password)\n")
	s := newCharServer(t, nil)
	body := []byte(`{"mediaId":1,"episodeNumber":1,"aniDBEpisode":"1","autoSelect":false,"playbackType":"nativeplayer","clientId":"char-client"}`)
	for _, client := range []charClient{clientLan, clientTailscale, clientTailscaleWeb, clientPublic} {
		for _, r := range []charRoute{{http.MethodPost, "/api/v1/debrid/stream/start"}, {http.MethodPost, "/api/v1/torrentstream/start"}} {
			a := s.serve(s.probeRequest(client, r, body, nil))
			fmt.Fprintf(out, "%s: %s %s -> %s\n", client, r.method, r.path, s.describe(a))
		}
	}
	out.WriteString("\n")
}

func strictModeName() string {
	switch {
	case security.IsStrict():
		return "strict"
	case security.IsHardened():
		return "hardened"
	case security.IsLax():
		return "lax"
	}
	return ""
}

// writeMiddlewareOrder records, one request each, which check answers first when several would
// refuse the request, and the headers the global middleware sets.
func writeMiddlewareOrder(t *testing.T, out *bytes.Buffer) {
	fmt.Fprintf(out, "== middleware order and headers\n")
	line := func(s *charServer, what string, a charAnswer) {
		fmt.Fprintf(out, "%s -> %s\n", what, s.describe(a))
	}
	gated := charRoute{http.MethodPatch, "/api/v1/settings"} // UpdateSettings feature, privileged

	// Password + lockdown + enforced profiles + strict: the password check answers first.
	t.Run("all checks", func(t *testing.T) {
		t.Setenv(profiles.EnforceEnvVar, "true")
		s := newCharServer(t, func(app *core.App) { lockDown(app); setPassword(app) })
		line(s, "password+lockdown+enforced, no token: PATCH /api/v1/settings", s.probe(clientLan, gated, nil))
		h := http.Header{"X-Seanime-Token": []string{"char-password-hash"}}
		line(s, "password+lockdown+enforced, token: PATCH /api/v1/settings", s.probe(clientLan, gated, h))
		h2 := http.Header{"X-Seanime-Token": []string{"char-password-hash"}, profiles.HeaderName: []string{"not-a-profile-token"}}
		line(s, "password+lockdown+enforced, token, bad profile token: PATCH /api/v1/settings", s.probe(clientLan, gated, h2))
		line(s, "password+lockdown+enforced, token: GET /api/v1/status (public)", s.probe(clientLan, charRoute{http.MethodGet, "/api/v1/status"}, h))
		line(s, "password+lockdown+enforced, no token: GET /api/v1/status (public)", s.probe(clientLan, charRoute{http.MethodGet, "/api/v1/status"}, nil))
	})
	t.Run("lockdown and enforced", func(t *testing.T) {
		t.Setenv(profiles.EnforceEnvVar, "true")
		s := newCharServer(t, lockDown)
		line(s, "lockdown+enforced: PATCH /api/v1/settings", s.probe(clientLan, gated, nil))
		line(s, "lockdown+enforced: GET /api/v1/settings", s.probe(clientLan, charRoute{http.MethodGet, "/api/v1/settings"}, nil))
	})
	t.Run("trusted local boundary before the routes", func(t *testing.T) {
		s := newCharServer(t, nil)
		// The privileged path boundary (trustedLocalRequestMiddleware) answers before CORS and
		// before the /api/v1 checks.
		for _, r := range []charRoute{
			{http.MethodPost, "/api/v1/open-in-explorer"},
			{http.MethodPost, "/api/v1/directory-selector"},
			{http.MethodPost, "/api/v1/download-torrent-file"},
			{http.MethodGet, "/api/v1/status"},
		} {
			line(s, "foreign: "+r.method+" "+r.path, s.probe(clientForeign, r, nil))
			line(s, "lan: "+r.method+" "+r.path, s.probe(clientLan, r, nil))
		}
	})
	t.Run("headers", func(t *testing.T) {
		s := newCharServer(t, func(app *core.App) { app.Config.Server.AccessAllowlist = []string{"tv.lan"} })
		show := func(what string, req *http.Request) {
			a := s.serve(req)
			var names []string
			for _, k := range []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Access-Control-Allow-Headers", "Access-Control-Expose-Headers", "Access-Control-Allow-Methods", "Vary", "X-Seanime-Client-Id", "X-Seanime-Client-Id-Proof"} {
				v := a.header.Get(k)
				switch {
				case v == "":
					continue
				case k == "X-Seanime-Client-Id" || k == "X-Seanime-Client-Id-Proof":
					v = "<set>"
				}
				names = append(names, k+"="+v)
			}
			var cookies []string
			for _, c := range a.header.Values("Set-Cookie") {
				name, rest, _ := strings.Cut(c, "=")
				attrs := ""
				if i := strings.Index(rest, ";"); i >= 0 {
					attrs = rest[i:]
					// Expires changes with the clock.
					var kept []string
					for _, attr := range strings.Split(attrs, ";") {
						attr = strings.TrimSpace(attr)
						if attr == "" || strings.HasPrefix(attr, "Expires=") {
							continue
						}
						kept = append(kept, attr)
					}
					attrs = strings.Join(kept, "; ")
				}
				cookies = append(cookies, name+" ("+attrs+")")
			}
			fmt.Fprintf(out, "%s -> %d\n  headers: %s\n  cookies: %s\n", what, a.code, strings.Join(names, " | "), strings.Join(cookies, ", "))
		}
		show("GET /api/v1/status from the local web page", s.request(clientLocal, http.MethodGet, "/api/v1/status", nil, nil))
		show("GET /api/v1/status from a foreign page", s.request(clientForeign, http.MethodGet, "/api/v1/status", nil, nil))
		show("GET /api/v1/status from the TV (no origin)", s.request(clientLan, http.MethodGet, "/api/v1/status", nil, nil))
		allow := s.request(clientLan, http.MethodGet, "/api/v1/status", nil, http.Header{"Origin": []string{"http://tv.lan:3000"}})
		show("GET /api/v1/status from an allowlisted origin", allow)
		pre := s.request(clientLocal, http.MethodOptions, "/api/v1/settings", nil, http.Header{"Access-Control-Request-Method": []string{"PATCH"}})
		show("OPTIONS /api/v1/settings preflight from the local web page", pre)
		preForeign := s.request(clientForeign, http.MethodOptions, "/api/v1/settings", nil, http.Header{"Access-Control-Request-Method": []string{"PATCH"}})
		show("OPTIONS /api/v1/settings preflight from a foreign page", preForeign)
		head := s.request(clientLan, http.MethodHead, "/api/v1/status", nil, nil)
		show("HEAD /api/v1/status (the HEAD middleware answers like GET without a body)", head)
		withID := s.request(clientLan, http.MethodGet, "/api/v1/status", nil, http.Header{"Cookie": []string{"Seanime-Client-Id=11111111-2222-3333-4444-555555555555"}})
		show("GET /api/v1/status with a client id cookie", withID)
	})
	out.WriteString("\n")
}

// writeRateLimits records the failed-login limit (password check and websocket token) and the
// websocket upgrade limit, which share their counters per client address.
func writeRateLimits(t *testing.T, out *bytes.Buffer) {
	fmt.Fprintf(out, "== rate limits\n")
	t.Run("failed logins", func(t *testing.T) {
		s := newCharServer(t, setPassword)
		var codes []string
		for i := 0; i < 12; i++ {
			a := s.serve(s.request(clientLan, http.MethodGet, "/api/v1/settings", nil, nil))
			codes = append(codes, fmt.Sprint(a.code))
		}
		fmt.Fprintf(out, "12 requests without the password: %s\n", strings.Join(codes, " "))
		a := s.serve(s.request(clientLan, http.MethodGet, "/api/v1/settings", nil, http.Header{"X-Seanime-Token": []string{"char-password-hash"}}))
		fmt.Fprintf(out, "then with the password: %s\n", s.describe(a))
		a = s.serve(s.request(clientLan, http.MethodGet, "/api/v1/settings", nil, nil))
		fmt.Fprintf(out, "then without it again: %s\n", s.describe(a))
		a = s.serve(s.request(clientLan, http.MethodGet, "/events?token=wrong", nil, nil))
		fmt.Fprintf(out, "websocket with a wrong token: %s\n", s.describe(a))
		for i := 0; i < 11; i++ {
			s.serve(s.request(clientLan, http.MethodGet, "/api/v1/settings", nil, nil))
		}
		a = s.serve(s.request(clientLan, http.MethodGet, "/events?token=wrong", nil, nil))
		fmt.Fprintf(out, "websocket with a wrong token after 11 more failures: %s\n", s.describe(a))
		other := s.request(clientLan, http.MethodGet, "/api/v1/settings", nil, nil)
		other.RemoteAddr = "10.0.0.21:5000"
		fmt.Fprintf(out, "another address meanwhile: %s\n", s.describe(s.serve(other)))
	})
	t.Run("websocket upgrades", func(t *testing.T) {
		s := newCharServer(t, nil)
		counts := map[int]int{}
		var order []int
		for i := 0; i < 45; i++ {
			a := s.serve(s.request(clientLan, http.MethodGet, "/events", nil, nil))
			if counts[a.code] == 0 {
				order = append(order, a.code)
			}
			counts[a.code]++
		}
		var parts []string
		for _, c := range order {
			parts = append(parts, fmt.Sprintf("%d x%d", c, counts[c]))
		}
		fmt.Fprintf(out, "45 websocket requests (not upgrades) from one address: %s\n", strings.Join(parts, ", "))
	})
	out.WriteString("\n")
}
