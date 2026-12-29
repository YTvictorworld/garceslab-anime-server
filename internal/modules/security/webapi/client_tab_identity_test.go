package webapi

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"seanime/internal/core"
	"seanime/internal/host/legacyapp"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// tabResult is what the client identity middleware answered one request.
type tabResult struct {
	clientID  string // the context's client id
	presented string // RequestPresentedClientID
	header    string // the X-Seanime-Client-Id answered
	proof     string // the X-Seanime-Client-Id-Proof answered
	setCookie string // the client id cookie set ("" when none)
}

func tabIdentityHandler(secret string) *Handler {
	logger := zerolog.Nop()
	return NewHandler(Deps{App: legacyapp.New(&core.App{Config: &core.Config{}, Logger: &logger, ClientIdentitySecret: secret})})
}

// isTabClientIdOf reports whether clientID is a tab client id of browserID.
func isTabClientIdOf(clientID, browserID string) bool {
	if browserID == "" {
		return false
	}
	suffix, ok := strings.CutPrefix(clientID, browserID+clientTabSeparator)
	return ok && isTabSuffix(suffix)
}

func isTabSuffix(s string) bool {
	if len(s) != clientTabSuffixLen {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func runIdentity(t *testing.T, h *Handler, req *http.Request) tabResult {
	t.Helper()
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(req, rec)
	var res tabResult
	require.NoError(t, h.ClientIdentityMiddleware(func(c echo.Context) error {
		res.clientID, res.presented = RequestClientID(c), RequestPresentedClientID(c)
		return nil
	})(c))
	res.header = rec.Header().Get(clientIdHeaderName)
	res.proof = rec.Header().Get(clientIdProofHeaderName)
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == clientIdCookieName {
			res.setCookie = ck.Value
		}
	}
	return res
}

// tabRequest is a web tab's API request from a browser whose cookie holds browserID ("" none).
func tabRequest(browserID, clientID, proof string) *http.Request {
	req := newUntrustedClientIDRequest(http.MethodGet, "/api/v1/status")
	req.Header.Set(clientTabHeaderName, "1")
	if clientID != "" {
		req.Header.Set(clientIdHeaderName, clientID)
	}
	if proof != "" {
		req.Header.Set(clientIdProofHeaderName, proof)
	}
	if browserID != "" {
		req.AddCookie(&http.Cookie{Name: clientIdCookieName, Value: browserID})
	}
	return req
}

// #397: two tabs of one browser share the cookie, yet each gets a client id of its own, signed,
// and the cookie keeps the browser's id.
func TestEachWebTabGetsItsOwnClientId(t *testing.T) {
	h := tabIdentityHandler("secret")

	first := runIdentity(t, h, tabRequest("", "", ""))
	require.NotEmpty(t, first.setCookie, "a browser without the cookie gets one")
	browser := first.setCookie
	require.True(t, isTabClientIdOf(first.clientID, browser), "the tab's id is the browser's: %q / %q", first.clientID, browser)
	require.Equal(t, first.clientID, first.header)
	require.Equal(t, first.clientID, getSignedClientId(h.App, first.header, first.proof), "the answer is signed")
	require.Empty(t, first.presented, "made now, not named by the request")

	tabA := runIdentity(t, h, tabRequest(browser, "", ""))
	tabB := runIdentity(t, h, tabRequest(browser, "", ""))
	require.NotEqual(t, tabA.clientID, tabB.clientID, "two tabs are two devices")
	require.True(t, isTabClientIdOf(tabA.clientID, browser))
	require.True(t, isTabClientIdOf(tabB.clientID, browser))
	require.Equal(t, browser, tabA.setCookie, "the browser's cookie keeps the browser id (renewed)")
	require.Equal(t, browser, tabB.setCookie)

	// Each tab keeps its id with its proof; a tab's request never moves the cookie to it.
	again := runIdentity(t, h, tabRequest(browser, tabA.clientID, tabA.proof))
	require.Equal(t, tabA.clientID, again.clientID)
	require.Equal(t, tabA.clientID, again.presented)
	require.Equal(t, browser, again.setCookie)
	require.Equal(t, tabA.clientID, getSignedClientId(h.App, again.header, again.proof), "the proof is renewed")
}

// After a server restart a tab keeps its id because its proof still verifies: the secret is kept
// in the data directory (internal/shared/secretfile). Without a valid proof there is no way to an
// id. Security review of #402: a version that let a tab resume its id after a restart with a proof
// whose signature couldn't be checked could be forged (any {"endpoint":..,"exp":..}.x token).
func TestATabKeepsItsIdAfterARestartOnlyWithItsRealProof(t *testing.T) {
	const persisted = "secret-kept-in-the-data-directory"
	before := tabIdentityHandler(persisted)
	browser := runIdentity(t, before, tabRequest("", "", "")).setCookie
	tab := runIdentity(t, before, tabRequest(browser, "", ""))

	after := tabIdentityHandler(persisted) // the next run reads the same secret
	kept := runIdentity(t, after, tabRequest(browser, tab.clientID, tab.proof))
	require.Equal(t, tab.clientID, kept.clientID, "the real proof still verifies")
	ws := newUntrustedClientIDRequest(http.MethodGet, "/events?tab=1&id="+tab.clientID+"&proof="+tab.proof)
	ws.AddCookie(&http.Cookie{Name: clientIdCookieName, Value: browser})
	require.Equal(t, tab.clientID, runIdentity(t, after, ws).clientID, "and on the websocket")

	t.Run("a forged token gets a new id", func(t *testing.T) {
		claims := base64.RawURLEncoding.EncodeToString([]byte(`{"endpoint":"` + formatClientIdTokenSubject(tab.clientID) + `","iat":1,"exp":9999999999}`))
		for _, forged := range []string{claims + ".x", claims + "." + strings.Repeat("A", 43)} {
			got := runIdentity(t, after, tabRequest(browser, tab.clientID, forged))
			require.NotEqual(t, tab.clientID, got.clientID, forged)
			require.True(t, isTabClientIdOf(got.clientID, browser))
			ws := newUntrustedClientIDRequest(http.MethodGet, "/events?tab=1&id="+tab.clientID+"&proof="+forged)
			ws.AddCookie(&http.Cookie{Name: clientIdCookieName, Value: browser})
			require.NotEqual(t, tab.clientID, runIdentity(t, after, ws).clientID, "nor on the websocket")
		}
	})
	t.Run("no proof, or another id's proof, gets a new id", func(t *testing.T) {
		require.NotEqual(t, tab.clientID, runIdentity(t, after, tabRequest(browser, tab.clientID, "")).clientID)
		madeUp := browser + "~" + strings.Repeat("ab", 16)
		require.NotEqual(t, madeUp, runIdentity(t, after, tabRequest(browser, madeUp, "")).clientID)
		require.NotEqual(t, madeUp, runIdentity(t, after, tabRequest(browser, madeUp, tab.proof)).clientID)
	})
	t.Run("a lost secret means new ids", func(t *testing.T) {
		other := tabIdentityHandler("another-secret")
		require.NotEqual(t, tab.clientID, runIdentity(t, other, tabRequest(browser, tab.clientID, tab.proof)).clientID)
	})
	t.Run("the browser id itself, without its proof, gets a new id", func(t *testing.T) {
		got := runIdentity(t, after, tabRequest(browser, browser, ""))
		require.NotEqual(t, browser, got.clientID)
		require.True(t, isTabClientIdOf(got.clientID, browser))
	})
	t.Run("a cookie that holds a tab id isn't a browser id", func(t *testing.T) {
		got := runIdentity(t, after, tabRequest(tab.clientID, "", ""))
		require.False(t, strings.HasPrefix(got.clientID, tab.clientID))
		require.NotEmpty(t, got.setCookie)
		require.NotContains(t, got.setCookie, clientTabSeparator)
	})
}

// L3: a tab's answer renews the browser cookie's expiry, so a tab open for days still holds the
// cookie its id is tied to.
func TestATabsAnswerRenewsTheBrowserCookie(t *testing.T) {
	h := tabIdentityHandler("secret")
	browser := runIdentity(t, h, tabRequest("", "", "")).setCookie
	tab := runIdentity(t, h, tabRequest(browser, "", ""))
	rec := httptest.NewRecorder()
	c := echo.New().NewContext(tabRequest(browser, tab.clientID, tab.proof), rec)
	require.NoError(t, h.ClientIdentityMiddleware(func(echo.Context) error { return nil })(c))
	var renewed *http.Cookie
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == clientIdCookieName {
			renewed = ck
		}
	}
	require.NotNil(t, renewed, "the cookie is sent again")
	require.Equal(t, browser, renewed.Value)
	require.WithinDuration(t, time.Now().Add(24*time.Hour), renewed.Expires, time.Minute)
}

// The websocket of a tab says so with ?tab=1 and names its id with ?id=&proof=.
func TestATabsWebsocketUsesItsOwnClientId(t *testing.T) {
	h := tabIdentityHandler("secret")
	browser := runIdentity(t, h, tabRequest("", "", "")).setCookie
	tab := runIdentity(t, h, tabRequest(browser, "", ""))

	req := newUntrustedClientIDRequest(http.MethodGet, "/events?tab=1&id="+tab.clientID+"&proof="+tab.proof)
	req.AddCookie(&http.Cookie{Name: clientIdCookieName, Value: browser})
	ws := runIdentity(t, h, req)
	require.Equal(t, tab.clientID, ws.clientID)
	require.Equal(t, browser, ws.setCookie, "the cookie keeps the browser id")

	// Without ?tab=1 the websocket keeps the old rules (the TV, the apps).
	plain := newUntrustedClientIDRequest(http.MethodGet, "/events")
	plain.AddCookie(&http.Cookie{Name: clientIdCookieName, Value: browser})
	require.Equal(t, browser, runIdentity(t, h, plain).clientID)
}

// The clients that don't ask for a tab identity (the TV app, the mobile and desktop apps, a
// video element) keep the rules they had.
func TestClientsWithoutTheTabHeaderAreUnchanged(t *testing.T) {
	h := tabIdentityHandler("secret")
	proof := generateClientIdentityProof(h.App, "tv-1")

	tv := newUntrustedClientIDRequest(http.MethodGet, "/api/v1/status")
	tv.Header.Set(clientIdHeaderName, "tv-1")
	tv.Header.Set(clientIdProofHeaderName, proof)
	got := runIdentity(t, h, tv)
	require.Equal(t, "tv-1", got.clientID)
	require.Equal(t, "tv-1", got.setCookie, "as before, the signed id is written to the cookie")

	media := newUntrustedClientIDRequest(http.MethodGet, "/api/v1/directstream/stream?id=1")
	media.AddCookie(&http.Cookie{Name: clientIdCookieName, Value: "browser-1"})
	got = runIdentity(t, h, media)
	require.Equal(t, "browser-1", got.clientID, "a request without headers is the browser's")
	require.Empty(t, got.setCookie)
}

// #402 review: a tab never takes an unsigned claim. Trusted local apps may still name their id
// without a proof (resolveClientIdFromRequest, #403), but a page of the server's own origin on a
// trusted (LAN) address could otherwise send X-Seanime-Client-Tab with any client id and become
// that device.
func TestATabNeverTakesAnUnsignedClaimEvenFromATrustedAddress(t *testing.T) {
	h := tabIdentityHandler("secret")
	sameOriginLAN := func(path string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:43211"+path, nil)
		req.RemoteAddr = "192.168.1.20:51111"
		req.Header.Set("Origin", "http://192.168.1.10:43211")
		req.AddCookie(&http.Cookie{Name: clientIdCookieName, Value: "browser-1"})
		return req
	}
	for _, mk := range []func(string) *http.Request{
		sameOriginLAN,
		func(path string) *http.Request { return newTrustedClientIDRequest(http.MethodGet, path) },
	} {
		probe := mk("/api/v1/status")
		probe.Header.Set(clientIdHeaderName, "tv-victim")
		require.True(t, canAcceptClaimedClientId(h.App, probe), "the address is trusted for unsigned claims")

		api := mk("/api/v1/status")
		api.Header.Set(clientTabHeaderName, "1")
		api.Header.Set(clientIdHeaderName, "tv-victim")
		got := runIdentity(t, h, api)
		require.NotEqual(t, "tv-victim", got.clientID, "a tab can't name another client")
		require.Contains(t, got.clientID, clientTabSeparator)

		ws := mk("/events?tab=1&id=tv-victim")
		require.NotEqual(t, "tv-victim", runIdentity(t, h, ws).clientID, "nor on the websocket")

		// Without the tab header the old rule is unchanged (tracked in #403).
		old := mk("/api/v1/status")
		old.Header.Set(clientIdHeaderName, "tv-victim")
		require.Equal(t, "tv-victim", runIdentity(t, h, old).clientID)
	}
}
