package goja_bindings

// Characterization tests of refactor step S-18b (c), recorded on main before the JavaScript
// runtime moved into the extensions module and lost its package variables (the fetch clients,
// the always-allowed domains, the search syntax patterns and the JS name exceptions). The golden
// files lock what extensions see; rewrite them only on purpose:
//
//	go test ./<this package> -run Characterization -update-runtime-goldens

import (
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	gojautil "seanime/internal/util/goja"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

var updateRuntimeGoldens = flag.Bool("update-runtime-goldens", false, "rewrite the runtime characterization golden files")

func checkRuntimeGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateRuntimeGoldens {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(path, []byte(got), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "golden file missing; run with -update-runtime-goldens on main")
	require.Equal(t, string(want), got)
}

// Which URLs fetch lets an extension reach for each kind of allowed-domain list, including the
// domains every extension may reach (they are added to every list).
func TestFetchAllowedDomainsCharacterization(t *testing.T) {
	configs := [][]string{
		nil,
		{},
		{"*"},
		{"example.com"},
		{"*.example.com"},
		{"https://example.com/api/"},
		{"https://example.com/api"},
		{"http://example.com"},
		{"example.com:8443"},
		{"localhost"},
		{"example.com", "example.com"},
		{"api.github.com"},
	}
	urls := []string{
		"https://example.com",
		"https://example.com/",
		"https://example.com/api",
		"https://example.com/api/",
		"https://example.com/api/v1",
		"http://example.com",
		"https://example.com:8443/x",
		"https://sub.example.com",
		"https://other.com",
		"http://localhost:3000",
		"http://127.0.0.1:3000",
		"http://[::1]:3000",
		"https://api.github.com/repos",
		"https://raw.githubusercontent.com/a/b",
		"https://github.com",
		"https://shikimori.one",
		"https://anilist.co",
		"https://graphql.anilist.co",
		"https://myanimelist.net",
		"https://cdn.myanimelist.net/x.jpg",
		"https://seanime.app",
		"https://www.seanime.app",
		"https://trakt.tv",
		"https://api.trakt.tv",
		"https://kitsu.io",
		"https://api.simkl.com",
		"https://simkl.com",
		"https://fonts.gstatic.com",
		"https://gstatic.com",
		"https://www.googleapis.com",
		"https://evil.com/?u=anilist.co",
		"not a url",
		"",
	}

	var b strings.Builder
	vm := goja.New()
	for _, cfg := range configs {
		f := NewFetch("characterization", vm, cfg)
		fmt.Fprintf(&b, "allowed=%q\n", cfg)
		for _, u := range urls {
			fmt.Fprintf(&b, "  %-5v %q\n", f.isURLAllowed(u), u)
		}
		f.Close()
	}
	checkRuntimeGolden(t, "fetch_allowed_domains.golden", b.String())
}

// What a fetch request looks like to the server, with and without the Cloudflare bypass (the
// client the request is made from: user agent, default headers, method, body).
func TestFetchRequestCharacterization(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b strings.Builder
		fmt.Fprintf(&b, "%s %s\n", r.Method, r.URL.Path)
		names := make([]string, 0, len(r.Header))
		for name := range r.Header {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Fprintf(&b, "  %s: %q\n", name, r.Header.Values(name))
		}
		body := make([]byte, 1024)
		n, _ := r.Body.Read(body)
		fmt.Fprintf(&b, "  body: %q\n", body[:n])
		mu.Lock()
		seen = append(seen, b.String())
		mu.Unlock()
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	calls := []string{
		`fetch(%q + "/bypass")`,
		`fetch(%q + "/plain", { noCloudflareBypass: true })`,
		`fetch(%q + "/post", { method: "POST", body: { a: 1 } })`,
		`fetch(%q + "/headers", { method: "put", body: "text", headers: { "X-Test": "1", "User-Agent": "custom" }, noCloudflareBypass: true })`,
	}

	var out strings.Builder
	for _, call := range calls {
		mu.Lock()
		seen = nil
		mu.Unlock()

		vm := goja.New()
		f := BindFetch("characterization", vm, []string{"*"})
		lock := gojautil.RuntimeLock(vm)
		lock.Lock()
		val, err := vm.RunString(fmt.Sprintf(call, server.URL))
		require.NoError(t, err)
		promise := val.Export().(*goja.Promise)
		lock.Unlock()

		require.Eventually(t, func() bool {
			lock.Lock()
			defer lock.Unlock()
			return promise.State() != goja.PromiseStatePending
		}, 10*time.Second, 5*time.Millisecond)
		lock.Lock()
		state := promise.State()
		lock.Unlock()
		f.Close()

		mu.Lock()
		fmt.Fprintf(&out, "%s -> %v\n", fmt.Sprintf(call, "<server>"), state)
		for _, s := range seen {
			out.WriteString(s)
		}
		mu.Unlock()
	}
	checkRuntimeGolden(t, "fetch_requests.golden", out.String())
}

// How search queries are cleaned of search engine syntax ($scannerUtils helpers).
func TestSanitizeForSearchCharacterization(t *testing.T) {
	inputs := []string{
		"",
		"plain title",
		"  leading and trailing  ",
		"Re:Zero (Season 2) [BD]",
		`a|b"c'd~e*f?g\h^i!j{k}l`,
		"tab\there",
		"two\t\tTabs",
		"new\nline",
		"crlf\r\nline",
		"form\ffeed",
		"vertical\vtab",
		"vertical\v\vtabs",
		"nbsp  twice",
		"ideographic　　space",
		"many     spaces",
		"(((only syntax)))",
		"!",
		"Kaguya-sama: Love is War?",
		"Fate/stay night [Unlimited Blade Works]",
		"日本語 (タイトル)",
		"mixed \t\n spaces",
	}
	var b strings.Builder
	for _, in := range inputs {
		fmt.Fprintf(&b, "%q -> %q\n", in, sanitizeForSearch(in))
	}
	checkRuntimeGolden(t, "sanitize_for_search.golden", b.String())
}

// The JavaScript names Go fields and methods get (DefaultFieldMapper).
func TestConvertGoToJSNameCharacterization(t *testing.T) {
	names := []string{
		"", "A", "a", "ID", "Id", "URL", "URLs", "GetURL", "JSON", "JSONField", "GetField",
		"OAuth2", "OAuth", "OAuth2Token", "Oauth2", "HTTP2", "X509Cert", "_private", "__", "A_B",
		"MyHTTPServer", "lowerCase", "Ünicode", "ÜBER", "V2", "V2Api", "S3Bucket",
	}
	var b strings.Builder
	for _, n := range names {
		fmt.Fprintf(&b, "%q -> %q\n", n, convertGoToJSName(n))
	}
	checkRuntimeGolden(t, "go_to_js_names.golden", b.String())
}
