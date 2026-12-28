// Package playtoken signs the links of a playback session (plan #100, §12.2): the HLS playlists
// and segments a player fetches carry a token, since a video element or hls.js can't add the
// API's headers.
//
// It is not the server's existing link signer (core's GetServerPasswordHMACAuth): that one signs
// with the public constant "seanime-default-secret" when there is no server password, and its
// tokens last 24 h for any viewer. Here:
//   - the secret is 32 random bytes made when the server starts, never derived from the password
//     or a constant (a restart invalidates every token; sessions don't survive one either);
//   - a token is bound to the session id, the client id of the device that opened it and the URL
//     prefix it may open, so a token copied to another session or path is refused. The client id
//     is what the client identity middleware resolved, often the HttpOnly cookie, which proves
//     nothing by itself (client_identity.go): the binding stops a leaked link from being used by
//     a device with another cookie, not a device that also copies the cookie. The token is a
//     capability for one session, not proof of who the viewer is. Since #376's review it is a
//     plain bearer token: a request that names no client (a native HLS player sends no header
//     or cookie) is checked against the session's own device, so the token alone opens that
//     session's paths until the session ends; the client-id match only applies when a request
//     names a client;
//   - it lasts the session's life, at most MaxLifetime (12 h).
package playtoken

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
	"time"
)

// MaxLifetime is the longest a token lasts.
const MaxLifetime = 12 * time.Hour

// ErrBadToken is every refusal: malformed, forged, expired, or for another session, viewer or
// URL. One error, so an answer tells nothing about which check failed.
var ErrBadToken = errors.New("playtoken: the link isn't valid for this playback")

// Signer signs and checks playback tokens with the server's per-start secret.
type Signer struct {
	secret []byte
	now    func() time.Time
}

// New makes a signer with a fresh random secret.
func New() (*Signer, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	return &Signer{secret: secret, now: time.Now}, nil
}

// NewWithClock is New with the clock the expiry is checked against (tests).
func NewWithClock(now func() time.Time) (*Signer, error) {
	s, err := New()
	if err != nil {
		return nil, err
	}
	s.now = now
	return s, nil
}

// Sign returns a token for sessionID, opened by clientID, valid for the URLs under prefix during
// ttl (capped at MaxLifetime; 0 or less: MaxLifetime). The token is URL-safe.
func (s *Signer) Sign(sessionID, clientID, prefix string, ttl time.Duration) string {
	if ttl <= 0 || ttl > MaxLifetime {
		ttl = MaxLifetime
	}
	exp := s.now().Add(ttl).Unix()
	var e [8]byte
	binary.BigEndian.PutUint64(e[:], uint64(exp))
	return "v1." + base64.RawURLEncoding.EncodeToString(e[:]) + "." +
		base64.RawURLEncoding.EncodeToString(s.mac(sessionID, clientID, prefix, exp))
}

// Verify checks that token was signed for sessionID, clientID and prefix, hasn't expired, and
// that path is under prefix.
func (s *Signer) Verify(token, sessionID, clientID, prefix, path string) error {
	if sessionID == "" || clientID == "" || prefix == "" || !strings.HasPrefix(path, prefix) ||
		strings.Contains(path[len(prefix):], "..") {
		return ErrBadToken
	}
	rest, ok := strings.CutPrefix(token, "v1.")
	if !ok {
		return ErrBadToken
	}
	expPart, macPart, ok := strings.Cut(rest, ".")
	if !ok {
		return ErrBadToken
	}
	e, err := base64.RawURLEncoding.DecodeString(expPart)
	if err != nil || len(e) != 8 {
		return ErrBadToken
	}
	got, err := base64.RawURLEncoding.DecodeString(macPart)
	if err != nil {
		return ErrBadToken
	}
	exp := int64(binary.BigEndian.Uint64(e))
	if !hmac.Equal(got, s.mac(sessionID, clientID, prefix, exp)) {
		return ErrBadToken
	}
	now := s.now()
	if now.Unix() >= exp || time.Unix(exp, 0).Sub(now) > MaxLifetime {
		return ErrBadToken
	}
	return nil
}

func (s *Signer) mac(sessionID, clientID, prefix string, exp int64) []byte {
	h := hmac.New(sha256.New, s.secret)
	var e [8]byte
	binary.BigEndian.PutUint64(e[:], uint64(exp))
	// Lengths first, so no two different (session, client, prefix) give the same bytes.
	for _, part := range []string{"garceslab-playback-token/v1", sessionID, clientID, prefix} {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(part)))
		h.Write(n[:])
		h.Write([]byte(part))
	}
	h.Write(e[:])
	return h.Sum(nil)
}
