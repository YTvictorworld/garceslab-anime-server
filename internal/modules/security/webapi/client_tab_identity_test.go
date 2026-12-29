package webapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
	require.Empty(t, tabA.setCookie, "the browser's cookie stays as it is")
	require.Empty(t, tabB.setCookie)

	// Each tab keeps its id with its proof; a tab's request never moves the cookie to it.
	again := runIdentity(t, h, tabRequest(browser, tabA.clientID, tabA.proof))
	require.Equal(t, tabA.clientID, again.clientID)
	require.Equal(t, tabA.clientID, again.presented)
	require.Empty(t, again.setCookie)
	require.Equal(t, tabA.clientID, getSignedClientId(h.App, again.header, again.proof), "the proof is renewed")
}

// After a server restart (new proof secret) a tab keeps its id, because it belongs to the
// browser that sends it; nobody can take another browser's tab id that way.
func TestATabKeepsItsIdAfterARestartOnlyInItsOwnBrowser(t *testing.T) {
	before := tabIdentityHandler("secret-before")
	first := runIdentity(t, before, tabRequest("", "", ""))
	browser := first.setCookie
	tab := runIdentity(t, before, tabRequest(browser, "", ""))

	after := tabIdentityHandler("secret-after")
	require.Empty(t, getSignedClientId(after.App, tab.clientID, tab.proof), "the old proof is no longer valid")

	kept := runIdentity(t, after, tabRequest(browser, tab.clientID, tab.proof))
	require.Equal(t, tab.clientID, kept.clientID, "same browser: the tab keeps its id")
	require.Equal(t, tab.clientID, getSignedClientId(after.App, kept.header, kept.proof), "and gets a new proof")

	t.Run("another browser can't claim it", func(t *testing.T) {
		other := runIdentity(t, after, tabRequest("other-browser", tab.clientID, tab.proof))
		require.NotEqual(t, tab.clientID, other.clientID)
		require.True(t, isTabClientIdOf(other.clientID, "other-browser"))
	})
	t.Run("nor a request without the cookie", func(t *testing.T) {
		none := runIdentity(t, after, tabRequest("", tab.clientID, ""))
		require.NotEqual(t, tab.clientID, none.clientID)
		require.NotEqual(t, browser, none.setCookie)
	})
	t.Run("nor the browser id itself, without its proof", func(t *testing.T) {
		got := runIdentity(t, after, tabRequest(browser, browser, ""))
		require.NotEqual(t, browser, got.clientID)
		require.True(t, isTabClientIdOf(got.clientID, browser))
	})
	t.Run("nor a made-up suffix", func(t *testing.T) {
		for _, forged := range []string{browser + "~x", browser + "~" + strings.Repeat("G", 32), browser + "~~" + strings.Repeat("a", 31), browser + "~" + strings.Repeat("a", 31)} {
			got := runIdentity(t, after, tabRequest(browser, forged, ""))
			require.NotEqual(t, forged, got.clientID, forged)
		}
	})
	t.Run("a cookie that holds a tab id isn't a browser id", func(t *testing.T) {
		got := runIdentity(t, after, tabRequest(tab.clientID, tab.clientID+"~"+strings.Repeat("a", 32), ""))
		require.False(t, strings.HasPrefix(got.clientID, tab.clientID))
		require.NotEmpty(t, got.setCookie)
		require.NotContains(t, got.setCookie, clientTabSeparator)
	})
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
	require.Empty(t, ws.setCookie)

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
