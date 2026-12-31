package host

// Characterization tests of the profiles through their HTTP routes (refactor step S-12, profiles
// into their own module). They lock what the web and the TV get before the profiles move: the
// profile list, create, edit, delete, restore, select (with its HttpOnly cookie), the PIN and its
// lock, logout, the audit log, /status with the current profile, the enforced-profile answers,
// the per-profile settings, player preferences, theme and auto-select, the profile export of
// those settings, the "Now watching" viewer sessions and the single relayed playback lane. The
// expected answers are golden files in testdata/; regenerate them only on purpose:
//
//	go test ./internal/host -run Characterization -update-golden

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// profileVolatileKeys are the profile answers' times (on the wall clock) and session tokens.
var profileVolatileKeys = map[string]bool{
	"lastUsedAt": true, "expiresAt": true, "deletedAt": true, "startedAt": true, "lastSeen": true,
	"profileToken": true,
}

// profileTokenRe finds profile session tokens ("gp1.<id>.<expiry>.<signature>") in cookies.
var profileTokenRe = regexp.MustCompile(`gp1\.[0-9]+\.[0-9]+\.[A-Za-z0-9_-]+`)

func normalizeProfileVolatile(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if profileVolatileKeys[k] {
				switch x := val.(type) {
				case float64:
					if x != 0 {
						t[k] = "<time>"
					}
				case string:
					if x != "" && x != "0001-01-01T00:00:00Z" {
						t[k] = "<volatile>"
					}
				}
				continue
			}
			t[k] = normalizeProfileVolatile(val)
		}
		return t
	case []any:
		for i := range t {
			t[i] = normalizeProfileVolatile(t[i])
		}
		return t
	}
	return v
}

// profileRecorder is charRecorder with the profile answers' volatile values hidden, the viewer
// session ids replaced by stable names and some response headers recorded.
type profileRecorder struct {
	*charRecorder
	headers  []string
	sessions map[string]string
}

func newProfileRecorder(env *profilesTestEnv, headers ...string) *profileRecorder {
	return &profileRecorder{charRecorder: &charRecorder{env: env}, headers: headers, sessions: map[string]string{}}
}

func (r *profileRecorder) do(method, path, clientID, token string, body any) (int, any) {
	r.env.t.Helper()
	rec := r.serve(method, path, clientID, token, body, nil)
	return r.write(method, path, rec)
}

// serve sends the request; cookie, if set, is sent as the profile cookie instead of a header.
func (r *profileRecorder) serve(method, path, clientID, token string, body any, cookie *http.Cookie) *responseRecord {
	r.env.t.Helper()
	var rdr *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = strings.NewReader(string(b))
	} else {
		rdr = strings.NewReader("")
	}
	req := newCharRequest(method, path, rdr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if clientID != "" {
		req.Header.Set(clientIdHeaderName, clientID)
		req.Header.Set(clientIdProofHeaderName, generateClientIdentityProof(r.env.app, clientID))
	}
	if token != "" {
		req.Header.Set("X-Seanime-Profile", token)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return serveChar(r.env, req)
}

func (r *profileRecorder) write(method, path string, rec *responseRecord) (int, any) {
	r.env.t.Helper()
	var decoded, copied any
	if len(bytes.TrimSpace(rec.body)) > 0 {
		require.NoError(r.env.t, json.Unmarshal(rec.body, &decoded), "%s %s: %s", method, path, rec.body)
		require.NoError(r.env.t, json.Unmarshal(rec.body, &copied))
	}
	norm, err := json.MarshalIndent(normalizeVolatile(normalizeProfileVolatile(copied)), "", "  ")
	require.NoError(r.env.t, err)
	out := string(norm)
	for id, name := range r.sessions {
		out = strings.ReplaceAll(out, id, name)
	}
	for id, name := range r.sessions {
		path = strings.ReplaceAll(path, id, name)
	}
	r.out.WriteString(method + " " + path + " -> " + http.StatusText(rec.code) + "\n")
	for _, h := range r.headers {
		for _, v := range rec.header.Values(h) {
			if h == "Retry-After" {
				v = "<seconds>"
			}
			if h == "Set-Cookie" && !strings.HasPrefix(v, "Seanime-Profile=") {
				continue // the client id cookie has the wall clock in it
			}
			r.out.WriteString(h + ": " + profileTokenRe.ReplaceAllString(v, "<token>") + "\n")
		}
	}
	r.out.WriteString(out)
	r.out.WriteString("\n\n")
	return rec.code, decoded
}

func dataID(t *testing.T, res any) int64 {
	t.Helper()
	m, ok := res.(map[string]any)["data"].(map[string]any)
	require.True(t, ok, "response: %v", res)
	return int64(m["id"].(float64))
}

func dataToken(t *testing.T, res any) string {
	t.Helper()
	m, ok := res.(map[string]any)["data"].(map[string]any)
	require.True(t, ok, "response: %v", res)
	return m["profileToken"].(string)
}

func TestCharacterizationProfileManagementEndpoints(t *testing.T) {
	env := newProfilesTestEnv(t)
	r := newProfileRecorder(env, "Set-Cookie", "Retry-After")

	// First run: no profile, setup needed; the avatar catalog and its files are public.
	r.do("GET", "/api/v1/status", "tv", "", nil)
	r.do("GET", "/api/v1/profiles", "tv", "", nil)
	code, avatars := r.raw("GET", "/api/v1/avatars", "tv", "", nil)
	var catalog struct {
		Data []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(avatars, &catalog))
	first, _ := json.Marshal(catalog.Data[0])
	r.out.WriteString("GET /api/v1/avatars -> " + http.StatusText(code) + "\n" + itoa(int64(len(catalog.Data))) + " avatars, first: " + string(first) + "\n\n")
	for _, method := range []string{"GET", "HEAD"} {
		for _, file := range []string{"gl-lorelei-01.svg", "nope.svg", "..%2Fcatalog.json"} {
			rec := serveChar(env, newCharRequest(method, "/profile-avatars/"+file, strings.NewReader("")))
			r.out.WriteString(method + " /profile-avatars/" + file + " -> " + http.StatusText(rec.code) + "\n")
			for _, h := range []string{"Content-Type", "Cache-Control", "Cross-Origin-Resource-Policy", "X-Content-Type-Options", "Content-Security-Policy"} {
				if v := rec.header.Get(h); v != "" {
					r.out.WriteString(h + ": " + v + "\n")
				}
			}
			r.out.WriteString("body bytes: " + itoa(int64(len(rec.body))) + "\n\n")
		}
	}

	// Create: valid, with a PIN, and every validation error.
	_, ana := r.do("POST", "/api/v1/profiles", "tv", "", map[string]any{"name": "Ana", "avatarId": "gl-lorelei-01", "color": "#ff8800"})
	_, bob := r.do("POST", "/api/v1/profiles", "tv", "", map[string]any{"name": "  Bob  ", "avatarId": "gl-clay-02", "pin": "1234"})
	r.do("POST", "/api/v1/profiles", "tv", "", map[string]any{"name": "ana", "avatarId": "gl-lorelei-01"})
	r.do("POST", "/api/v1/profiles", "tv", "", map[string]any{"name": "", "avatarId": "gl-lorelei-01"})
	r.do("POST", "/api/v1/profiles", "tv", "", map[string]any{"name": strings.Repeat("x", 33), "avatarId": "gl-lorelei-01"})
	r.do("POST", "/api/v1/profiles", "tv", "", map[string]any{"name": "Carl", "avatarId": "nope"})
	r.do("POST", "/api/v1/profiles", "tv", "", map[string]any{"name": "Carl", "avatarId": "gl-lorelei-01", "color": "orange"})
	r.do("POST", "/api/v1/profiles", "tv", "", map[string]any{"name": "Carl", "avatarId": "gl-lorelei-01", "pin": "12"})
	r.do("POST", "/api/v1/profiles", "tv", "", "not an object")
	_, carl := r.do("POST", "/api/v1/profiles", "tv", "", map[string]any{"name": "Carl", "avatarId": "gl-planets-01"})
	anaID, bobID, carlID := itoa(dataID(t, ana)), itoa(dataID(t, bob)), itoa(dataID(t, carl))
	r.do("GET", "/api/v1/profiles", "tv", "", nil)

	// Edit: every field, the errors, a deleted or unknown profile. Since #101 only from the
	// profile's own session (the TV opens one for the profile it edits): without one 403
	// PROFILE_REQUIRED, from another profile's 403 PROFILE_NOT_YOURS.
	_, anaEdit := r.do("POST", "/api/v1/profiles/"+anaID+"/select", "tv-edit", "", nil)
	anaEditTok := dataToken(t, anaEdit)
	r.do("PATCH", "/api/v1/profiles/"+anaID, "tv-edit", anaEditTok, map[string]any{"name": "Ana María", "avatarId": "gl-sprouts-01", "color": "", "sortOrder": 5, "scoreFormat": "POINT_100", "titleLanguage": "ENGLISH"})
	r.do("PATCH", "/api/v1/profiles/"+anaID, "tv-edit", anaEditTok, map[string]any{"name": "Bob"})
	r.do("PATCH", "/api/v1/profiles/"+anaID, "tv-edit", anaEditTok, map[string]any{"scoreFormat": "POINT_7"})
	r.do("PATCH", "/api/v1/profiles/"+anaID, "tv-edit", anaEditTok, map[string]any{"titleLanguage": "KLINGON"})
	r.do("PATCH", "/api/v1/profiles/"+anaID, "tv-edit", anaEditTok, map[string]any{"avatarId": "nope"})
	r.do("PATCH", "/api/v1/profiles/"+anaID, "tv-edit", anaEditTok, map[string]any{})
	r.do("PATCH", "/api/v1/profiles/"+anaID, "tv", "", map[string]any{"name": "Anita"})
	r.do("PATCH", "/api/v1/profiles/"+bobID, "tv-edit", anaEditTok, map[string]any{"name": "Bobby"})
	r.do("PATCH", "/api/v1/profiles/999", "tv-edit", anaEditTok, map[string]any{"name": "X"})
	r.do("PATCH", "/api/v1/profiles/abc", "tv-edit", anaEditTok, map[string]any{"name": "X"})

	// Select: no client id, no PIN, the PIN (required, wrong, right), the cookie, unknown profile.
	r.do("POST", "/api/v1/profiles/"+anaID+"/select", "", "", nil)
	_, anaSel := r.do("POST", "/api/v1/profiles/"+anaID+"/select", "tv", "", nil)
	anaTok := dataToken(t, anaSel)
	r.do("POST", "/api/v1/profiles/"+bobID+"/select", "web", "", nil)
	r.do("POST", "/api/v1/profiles/"+bobID+"/select", "web", "", map[string]any{"pin": "9999"})
	_, bobSel := r.do("POST", "/api/v1/profiles/"+bobID+"/select", "web", "", map[string]any{"pin": "1234"})
	bobTok := dataToken(t, bobSel)
	r.do("POST", "/api/v1/profiles/999/select", "tv", "", nil)

	// /status with the current profile: by header, by cookie, with another client's token, with
	// a broken token.
	r.do("GET", "/api/v1/status", "tv", anaTok, nil)
	r.write("GET", "/api/v1/status (cookie)", r.serve("GET", "/api/v1/status", "web", "", nil, &http.Cookie{Name: "Seanime-Profile", Value: bobTok}))
	r.do("GET", "/api/v1/status", "web", anaTok, nil)
	r.do("GET", "/api/v1/status", "tv", "gp1.1.1.nope", nil)

	// The PIN: change, remove, set; a change closes the profile's sessions.
	r.do("PUT", "/api/v1/profiles/"+bobID+"/pin", "web", bobTok, map[string]any{"pin": "12"})
	r.do("PUT", "/api/v1/profiles/"+bobID+"/pin", "web", bobTok, map[string]any{"pin": "4321"})
	r.do("GET", "/api/v1/status", "web", bobTok, nil)
	r.do("PUT", "/api/v1/profiles/"+bobID+"/pin", "web", "", map[string]any{"pin": nil})
	r.do("PUT", "/api/v1/profiles/"+carlID+"/pin", "web", "", map[string]any{"pin": nil})
	// #101: setting a PIN needs the profile's own session; another profile's answers 403.
	r.do("PUT", "/api/v1/profiles/"+carlID+"/pin", "web", "", map[string]any{"pin": "123456"})
	r.do("PUT", "/api/v1/profiles/"+carlID+"/pin", "tv-edit", anaEditTok, map[string]any{"pin": "123456"})
	_, carlSel := r.do("POST", "/api/v1/profiles/"+carlID+"/select", "tv-edit", "", nil)
	r.do("PUT", "/api/v1/profiles/"+carlID+"/pin", "tv-edit", dataToken(t, carlSel), map[string]any{"pin": "123456"})
	r.do("PUT", "/api/v1/profiles/999/pin", "web", "", map[string]any{"pin": "1234"})

	// Five wrong PINs lock the profile (429 with Retry-After), even for the right PIN.
	for i := 0; i < 5; i++ {
		r.do("POST", "/api/v1/profiles/"+carlID+"/select", "tv", "", map[string]any{"pin": "000000"})
	}
	r.do("POST", "/api/v1/profiles/"+carlID+"/select", "tv", "", map[string]any{"pin": "123456"})

	// Logout clears the cookie; the token itself still works until it expires.
	r.do("POST", "/api/v1/profiles/logout", "tv", anaTok, nil)
	r.do("POST", "/api/v1/profiles/logout", "", "", nil)
	r.do("GET", "/api/v1/status", "tv", anaTok, nil)

	// Delete: the current profile's cookie is cleared; its token stops working; restore.
	_, bobSel = r.do("POST", "/api/v1/profiles/"+bobID+"/select", "web", "", nil)
	bobTok = dataToken(t, bobSel)
	r.do("DELETE", "/api/v1/profiles/"+bobID, "web", bobTok, nil)
	r.do("DELETE", "/api/v1/profiles/"+bobID, "web", "", nil)
	r.do("DELETE", "/api/v1/profiles/999", "web", "", nil)
	r.do("GET", "/api/v1/status", "web", bobTok, nil)
	r.do("POST", "/api/v1/profiles/"+bobID+"/select", "web", "", nil)
	r.do("PATCH", "/api/v1/profiles/"+bobID, "web", "", map[string]any{"name": "Bobby"})
	r.do("PUT", "/api/v1/profiles/"+bobID+"/pin", "web", "", map[string]any{"pin": "1234"})
	r.do("GET", "/api/v1/profiles", "tv", "", nil)
	r.do("GET", "/api/v1/profiles?deleted=true", "tv", "", nil)
	r.do("POST", "/api/v1/profiles/"+anaID+"/restore", "tv", "", nil)
	r.do("POST", "/api/v1/profiles/"+bobID+"/restore", "tv", "", nil)
	r.do("POST", "/api/v1/profiles/999/restore", "tv", "", nil)
	r.do("GET", "/api/v1/profiles", "tv", "", nil)

	// The audit log, newest first, and its limit.
	r.do("GET", "/api/v1/profiles/audit", "tv", anaTok, nil)
	r.do("GET", "/api/v1/profiles/audit?limit=3", "tv", anaTok, nil)

	r.check(t, "profiles_management_characterization.golden")
}

func TestCharacterizationProfilesEnforcedAndSettings(t *testing.T) {
	env, _ := newM2EnvWithClock(t, steppingClock())
	ana, tokA := env.session("Ana", "tv")
	_, tokB := env.session("Bruno", "web")
	r := newProfileRecorder(env, "Set-Cookie")

	// Enforced: the public routes answer without a profile, user data needs one.
	r.do("GET", "/api/v1/status", "tv", "", nil)
	r.do("GET", "/api/v1/profiles", "tv", "", nil)
	r.do("GET", "/api/v1/profiles/audit", "tv", "", nil)
	r.do("GET", "/api/v1/settings", "tv", "", nil)
	r.do("GET", "/api/v1/theme", "tv", "", nil)
	r.do("GET", "/api/v1/profiles/me/settings", "tv", "", nil)
	r.do("GET", "/api/v1/profiles/me/player-prefs", "tv", "", nil)
	r.do("GET", "/api/v1/profiles/viewers", "tv", "", nil)
	r.do("GET", "/api/v1/anilist/collection", "tv", "", nil)
	r.do("GET", "/api/v1/anilist/collection", "tv", "gp1.1.1.nope", nil)
	r.do("GET", "/api/v1/anilist/collection", "web", tokA, nil) // another client's token
	r.do("PATCH", "/api/v1/profiles/"+itoa(ana.ID), "tv", "", map[string]any{"name": "Anna"})

	// /status with a profile: the profile is the user, its theme and effective settings.
	r.do("GET", "/api/v1/status", "tv", tokA, nil)

	// The profile's settings: get, patch (overrides, reset, errors), effective values.
	r.do("GET", "/api/v1/profiles/me/settings", "tv", tokA, nil)
	r.do("PATCH", "/api/v1/profiles/me/settings", "tv", tokA, map[string]any{"library": map[string]any{"autoUpdateProgress": false, "enableWatchContinuity": false}, "anilist": map[string]any{"hideAudienceScore": true}, "markWatchingOnStart": false, "completedAction": "CURRENT"})
	r.do("PATCH", "/api/v1/profiles/me/settings", "tv", tokA, map[string]any{"completedAction": "NOPE"})
	r.do("PATCH", "/api/v1/profiles/me/settings", "tv", tokA, map[string]any{"unknown": 1})
	r.do("PATCH", "/api/v1/profiles/me/settings", "tv", tokA, map[string]any{"anilist": nil})
	r.do("GET", "/api/v1/profiles/me/settings", "web", tokB, nil)
	// The global settings routes keep the per-profile fields per profile.
	r.do("PATCH", "/api/v1/settings/path", "tv", tokA, map[string]any{"path": "library.autoPlayNextEpisode", "value": true})
	r.do("PATCH", "/api/v1/settings/path", "tv", tokA, map[string]any{"path": "library.autoPlayNextEpisode", "value": "yes"})
	r.do("GET", "/api/v1/profiles/me/settings", "tv", tokA, nil)
	r.do("GET", "/api/v1/settings", "tv", tokA, nil)
	r.do("GET", "/api/v1/settings", "web", tokB, nil)

	// Player preferences per profile.
	r.do("GET", "/api/v1/profiles/me/player-prefs", "tv", tokA, nil)
	r.do("PATCH", "/api/v1/profiles/me/player-prefs", "tv", tokA, map[string]any{"tv": map[string]any{"preferredSubtitleLanguages": "spa,eng", "subtitleFontSize": 120, "speed": 1.25}, "web": map[string]any{"videoCore": map[string]any{"volume": 0.5}}})
	r.do("PATCH", "/api/v1/profiles/me/player-prefs", "tv", tokA, map[string]any{"tv": map[string]any{"autoPlay": false}})
	r.do("PATCH", "/api/v1/profiles/me/player-prefs", "tv", tokA, map[string]any{"tv": map[string]any{"subtitleFontSize": "big"}})
	r.do("PATCH", "/api/v1/profiles/me/player-prefs", "tv", tokA, map[string]any{"tv": map[string]any{"subtitleSize": 1}})
	r.do("PATCH", "/api/v1/profiles/me/player-prefs", "tv", tokA, map[string]any{"nope": 1})
	r.do("GET", "/api/v1/profiles/me/player-prefs", "tv", tokA, nil)
	r.do("GET", "/api/v1/profiles/me/player-prefs", "web", tokB, nil)

	// The theme and the torrent auto-select profile, per profile.
	r.do("GET", "/api/v1/theme", "tv", tokA, nil)
	r.do("PATCH", "/api/v1/theme", "tv", tokA, map[string]any{"theme": map[string]any{"animeEntryScreenLayout": "stacked", "enableColorSettings": true}})
	r.do("GET", "/api/v1/theme", "tv", tokA, nil)
	r.do("GET", "/api/v1/theme", "web", tokB, nil)
	r.do("GET", "/api/v1/auto-select/profile", "tv", tokA, nil)
	r.do("POST", "/api/v1/auto-select/profile", "tv", tokA, map[string]any{"profile": map[string]any{"providers": []string{"nyaa"}, "resolutions": []string{"1080p"}, "preferredLanguages": []string{"spa"}}})
	r.do("GET", "/api/v1/auto-select/profile", "tv", tokA, nil)
	r.do("GET", "/api/v1/auto-select/profile", "web", tokB, nil)

	// The export carries the settings, the player preferences, the theme and the auto-select.
	r.do("GET", "/api/v1/profiles/"+itoa(ana.ID)+"/export", "web", tokB, nil)
	r.do("DELETE", "/api/v1/auto-select/profile", "tv", tokA, nil)
	r.do("GET", "/api/v1/auto-select/profile", "tv", tokA, nil)
	r.do("GET", "/api/v1/status", "tv", tokA, nil)

	r.check(t, "profiles_enforced_characterization.golden")
}

func TestCharacterizationViewerSessionsAndLane(t *testing.T) {
	env, _, provider := newViewersEnv(t)
	r := newProfileRecorder(env)
	type viewer struct{ client, token string }
	var vs []viewer
	for _, name := range []string{"Ana", "Bob", "Carl", "Dana"} {
		client := "tv-" + strings.ToLower(name)
		_, token := env.session(name, client)
		vs = append(vs, viewer{client, token})
	}

	r.do("GET", "/api/v1/profiles/viewers", vs[0].client, vs[0].token, nil)

	// Three direct streams take the three slots (one at a time, so the order is fixed); the
	// fourth gets LANES_FULL.
	for i := 0; i < 3; i++ {
		code, _ := startDirect(env, vs[i].client, vs[i].token, i+1)
		require.Equal(t, http.StatusOK, code)
		mediaID := i + 1
		waitUntil(t, "the session of viewer "+itoa(int64(i)), func() bool {
			for _, s := range env.app.ViewerSessions().List() {
				if s.MediaID == mediaID {
					return true
				}
			}
			return false
		})
	}
	for _, s := range env.app.ViewerSessions().List() {
		r.sessions[s.ID] = "<session of " + s.ProfileName + ">"
	}
	code, res := startDirect(env, vs[3].client, vs[3].token, 4)
	r.out.WriteString("POST /api/v1/debrid/stream/start (4th viewer) -> " + http.StatusText(code) + "\n")
	b, _ := json.MarshalIndent(res, "", "  ")
	r.out.Write(b)
	r.out.WriteString("\n\n")
	r.do("GET", "/api/v1/profiles/viewers", vs[0].client, vs[0].token, nil)

	// The relayed lane is one of the slots: full while three sessions play.
	r.do("POST", "/api/v1/mediastream/request", vs[3].client, vs[3].token, map[string]any{})

	// Stopping a session from Settings frees its slot; an unknown session is 404.
	var ids []string
	for id := range r.sessions {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return r.sessions[ids[i]] < r.sessions[ids[j]] })
	r.do("POST", "/api/v1/profiles/viewers/"+ids[1]+"/stop", vs[0].client, vs[0].token, nil)
	r.do("POST", "/api/v1/profiles/viewers/nope/stop", vs[0].client, vs[0].token, nil)
	r.do("GET", "/api/v1/profiles/viewers", vs[0].client, vs[0].token, nil)

	// The relayed lane: Dana takes it (the playback route itself fails here, there is nothing to
	// play), then it is busy for another profile (409 PLAYBACK_BUSY) and shows in "Now watching".
	r.do("POST", "/api/v1/mediastream/request", vs[3].client, vs[3].token, map[string]any{})
	r.do("POST", "/api/v1/mediastream/request", vs[1].client, vs[1].token, map[string]any{})
	r.do("GET", "/api/v1/profiles/viewers", vs[0].client, vs[0].token, nil)
	for i := 0; i < 3; i++ {
		close(provider.gate("item-hash" + itoa(int64(i+1))))
	}

	r.check(t, "profiles_viewers_characterization.golden")
}

// responseRecord is what the characterization tests keep of an answer.
type responseRecord struct {
	code   int
	header http.Header
	body   []byte
}

func newCharRequest(method, path string, body *strings.Reader) *http.Request {
	req := httptest.NewRequest(method, "http://127.0.0.1:43211"+path, body)
	req.RemoteAddr = "127.0.0.1:50000"
	return req
}

func serveChar(env *profilesTestEnv, req *http.Request) *responseRecord {
	rec := httptest.NewRecorder()
	env.e.ServeHTTP(rec, req)
	return &responseRecord{code: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
}
