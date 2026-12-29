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
//   - a tab whose proof no longer validates because the server restarted (the proofs' secret is
//     new on every start) keeps its client id only when all of these hold (tabResumable):
//     the server started less than tabRestartWindow ago; the request presents the proof it had,
//     a token made out to that very client id and not expired (only its signature, from the
//     previous run, can't be checked); the id is of the browser that sends it (its prefix is the
//     request's own client id cookie); and no websocket of that id is open right now. So nobody
//     takes over a tab that is open, and outside the minutes after a start there is no way in
//     without a valid proof;
//   - otherwise the tab gets a new client id of this browser.
//
// The cookie keeps the browser id (it is not overwritten by a tab's id): requests that can't
// send headers (a video element, a subtitle or font file) are the browser's, not a tab's.
// Clients that don't send the header (the TV app, the mobile and desktop apps) keep the rules
// of client_identity.go unchanged.

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	clientTabHeaderName = "X-Seanime-Client-Tab"
	clientTabQueryParam = "tab"
	// clientTabSeparator separates the browser id from the tab suffix in a tab's client id.
	clientTabSeparator = "~"
	clientTabSuffixLen = 32 // hex characters (16 random bytes)
	// tabRestartWindow is how long after the server started a tab may resume its id with the
	// proof of the previous run (the tabs open at the restart reconnect within seconds).
	tabRestartWindow = 10 * time.Minute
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
// whether the request itself named the client id (false: made now). resumable says whether an
// unproven tab id of this browser may be kept (tabResumable; nil: never).
func resolveTabClientIdentity(app App, req *http.Request, cookieValue string, resumable func(clientID, proof string) bool) (clientID, browserID string, presented bool) {
	browserID = browserIdFromCookie(cookieValue)
	if browserID == "" {
		browserID = uuid.New().String()
	}

	// A proven client id (signed header or websocket query), or one a trusted app may claim.
	if id := getClientIdFromRequest(app, req); id != "" {
		return id, browserID, true
	}
	claimed := getClaimedClientIdFromRequest(req)
	if claimed != "" && canAcceptClaimedClientId(app, req) {
		return claimed, browserID, true
	}
	// A tab of this browser whose proof is from before a server restart.
	if isTabClientIdOf(claimed, browserIdFromCookie(cookieValue)) && resumable != nil && resumable(claimed, getClaimedProofFromRequest(req)) {
		return claimed, browserID, true
	}
	return newTabClientId(browserID), browserID, false
}

// getClaimedProofFromRequest is the proof the request presents with its claimed client id.
func getClaimedProofFromRequest(req *http.Request) string {
	if req == nil {
		return ""
	}
	if proof := strings.TrimSpace(req.Header.Get(clientIdProofHeaderName)); proof != "" {
		return proof
	}
	if req.URL != nil && req.URL.Path == "/events" {
		return strings.TrimSpace(req.URL.Query().Get(clientIdProofQueryParam))
	}
	return ""
}

// tabResumable reports whether a tab may keep clientID without a valid proof, after a restart:
// in the first minutes of this server, with its old proof made out to that id and not expired,
// and with no websocket of that id open now (see the top of the file).
func (h *Handler) tabResumable(clientID, proof string) bool {
	now := h.now()
	if now.Sub(h.startedAt) > tabRestartWindow {
		return false
	}
	if !proofIsMadeOutTo(proof, clientID, now) {
		return false
	}
	list := h.connectedClients.Load()
	if list == nil {
		return false // can't tell whether the tab is open: never resume
	}
	for _, id := range (*list)() {
		if id == clientID {
			return false
		}
	}
	return true
}

// proofIsMadeOutTo reports whether proof is a client id token (claims.signature) whose claims name
// clientID and haven't expired. The signature isn't checked: it is from the previous run.
func proofIsMadeOutTo(proof, clientID string, now time.Time) bool {
	claimsB64, signature, ok := strings.Cut(proof, ".")
	if !ok || claimsB64 == "" || signature == "" {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(claimsB64, "="))
	if err != nil {
		return false
	}
	var claims struct {
		Endpoint  string `json:"endpoint"`
		ExpiresAt int64  `json:"exp"`
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		return false
	}
	return claims.Endpoint == formatClientIdTokenSubject(clientID) && claims.ExpiresAt >= now.Unix()
}
