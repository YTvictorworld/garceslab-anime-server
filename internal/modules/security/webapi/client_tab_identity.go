package webapi

// Garceslab Anime (#397): each browser tab of the web app is its own device.
//
// The client id cookie is one for the whole browser, so every tab had the same client id: the
// player events sent to that client id reached every tab (starting an episode in one tab opened
// the player in all of them), and two tabs counted as one device. A web tab now asks for an
// identity of its own with the X-Seanime-Client-Tab header (or ?tab=1 on /events):
//
//   - the tab's client id is "<browser id>~<tab suffix>", where the browser id is the cookie's
//     client id and the suffix is random, made by the server;
//   - the tab proves it with the signed proof, as any client (the header or ?id=&proof=);
//   - a proof keeps verifying after a restart: the secret that signs it is kept in the data
//     directory (client-identity.secret, internal/core). There is no way to keep a client id
//     without its valid proof (an earlier version let a tab resume its id after a restart with a
//     proof whose signature couldn't be checked, which could be forged; it is gone);
//   - otherwise the tab gets a new client id of this browser.
//
// The cookie keeps the browser id (it is not overwritten by a tab's id): requests that can't
// send headers (a video element, a subtitle or font file) are the browser's, not a tab's.
// Clients that don't send the header (the TV app, the mobile and desktop apps) keep the rules
// of client_identity.go unchanged.

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

const (
	clientTabHeaderName = "X-Seanime-Client-Tab"
	clientTabQueryParam = "tab"
	// clientTabSeparator separates the browser id from the tab suffix in a tab's client id.
	clientTabSeparator = "~"
	clientTabSuffixLen = 32 // hex characters (16 random bytes)
)

// requestWantsTabIdentity reports whether the request comes from a web tab that wants a client
// id of its own (the header, or ?tab=1 on the websocket).
func requestWantsTabIdentity(req *http.Request) bool {
	if req == nil {
		return false
	}
	if isTruthy(req.Header.Get(clientTabHeaderName)) {
		return true
	}
	return req.URL != nil && req.URL.Path == "/events" && isTruthy(req.URL.Query().Get(clientTabQueryParam))
}

func isTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes":
		return true
	}
	return false
}

// browserIdFromCookie is the browser id the cookie holds, or "" when it holds none usable (a
// tab's client id is never a browser id: it would nest).
func browserIdFromCookie(cookieValue string) string {
	v := strings.TrimSpace(cookieValue)
	if v == "" || strings.Contains(v, clientTabSeparator) {
		return ""
	}
	return v
}

func newTabClientId(browserID string) string {
	b := make([]byte, clientTabSuffixLen/2)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand doesn't fail on supported systems; a UUID's random bits are the fallback.
		u := uuid.New()
		copy(b, u[:])
	}
	return browserID + clientTabSeparator + hex.EncodeToString(b)
}

// resolveTabClientIdentity returns the tab's client id, the browser id the cookie must hold, and
// whether the request itself named the client id (false: made now). Only a proven client id is
// kept; anything else gets a new id. A tab always gets a signed proof, so it never needs the
// unsigned claim that trusted local apps may make (client_identity.go): taking it here would let
// any page of the server's own origin on a trusted address name any client id (#402 review).
func resolveTabClientIdentity(app App, req *http.Request, cookieValue string) (clientID, browserID string, presented bool) {
	browserID = browserIdFromCookie(cookieValue)
	if browserID == "" {
		browserID = uuid.New().String()
	}
	if id := getClientIdFromRequest(app, req); id != "" {
		return id, browserID, true
	}
	return newTabClientId(browserID), browserID, false
}
