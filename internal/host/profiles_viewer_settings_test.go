package host

import (
	"net/http"
	"seanime/internal/database/models"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#101): the viewer settings that were global (trailers, availability, the
// streaming preferences) are per profile, a profile's name, avatar and PIN change only from its
// own session, and the TV's profile screens keep working.

// newViewerSettingsEnv is newM2Env with debrid and torrent streaming settings saved.
func newViewerSettingsEnv(t *testing.T) *profilesTestEnv {
	t.Helper()
	env, _ := newM2Env(t)
	saved, err := env.app.Database.UpsertDebridSettings(&models.DebridSettings{
		BaseModel: models.BaseModel{ID: 1}, Enabled: true, Provider: "torbox", ApiKey: "fake-key-101",
		StreamAutoSelect: false, StreamPreferredResolution: "1080", IncludeDebridStreamInLibrary: false,
	})
	require.NoError(t, err)
	env.app.SetDebridSettings(saved)
	_, err = env.app.Database.UpsertTorrentstreamSettings(&models.TorrentstreamSettings{
		BaseModel: models.BaseModel{ID: 1}, Enabled: false, AutoSelect: true, PreferredResolution: "", IncludeInLibrary: false,
	})
	require.NoError(t, err)
	return env
}

func dataField(t *testing.T, res map[string]any, path ...string) any {
	t.Helper()
	var cur any = res["data"]
	for _, k := range path {
		m, ok := cur.(map[string]any)
		require.True(t, ok, "%v at %q: %v", path, k, res)
		cur = m[k]
	}
	return cur
}

// The TV reads the streaming preferences from /status, in the same fields: each profile sees its
// own, the server's values stay for the others and for requests without a profile.
func TestStatusShowsTheProfilesStreamingPreferences(t *testing.T) {
	env := newViewerSettingsEnv(t)
	_, tokA := env.session("Ana", "tv")
	_, tokB := env.session("Bruno", "web")

	code, res := env.call("PATCH", "/api/v1/profiles/me/settings", "tv", tokA, map[string]any{
		"debrid":  map[string]any{"streamAutoSelect": true, "streamPreferredResolution": "720", "includeDebridStreamInLibrary": true},
		"library": map[string]any{"disableAnimeCardTrailers": true, "showTorrentAvailability": true},
	})
	require.Equal(t, 200, code, res)

	code, res = env.call("GET", "/api/v1/status", "tv", tokA, nil)
	require.Equal(t, 200, code)
	assert.Equal(t, true, dataField(t, res, "debridSettings", "streamAutoSelect"))
	assert.Equal(t, "720", dataField(t, res, "debridSettings", "streamPreferredResolution"))
	assert.Equal(t, true, dataField(t, res, "debridSettings", "includeDebridStreamInLibrary"))
	assert.Equal(t, "torbox", dataField(t, res, "debridSettings", "provider"), "the service is the server's")
	assert.Equal(t, true, dataField(t, res, "debridSettings", "apiKeyConfigured"))
	assert.Nil(t, dataField(t, res, "debridSettings", "apiKey"), "never the key")
	assert.Equal(t, true, dataField(t, res, "settings", "library", "disableAnimeCardTrailers"))
	assert.Equal(t, true, dataField(t, res, "settings", "library", "showTorrentAvailability"))

	code, res = env.call("GET", "/api/v1/status", "web", tokB, nil)
	require.Equal(t, 200, code)
	assert.Equal(t, "1080", dataField(t, res, "debridSettings", "streamPreferredResolution"), "another profile keeps the server's value")
	assert.Equal(t, false, dataField(t, res, "debridSettings", "streamAutoSelect"))
	assert.Equal(t, false, dataField(t, res, "settings", "library", "disableAnimeCardTrailers"))

	stored, _ := env.app.Database.GetDebridSettings()
	assert.Equal(t, "1080", stored.StreamPreferredResolution, "the global value didn't change")
	assert.False(t, stored.StreamAutoSelect)
}

// PATCH /profiles/me/settings takes the new sections key by key, checks the resolutions and
// refuses unknown keys.
func TestMyProfileSettingsStreamingSections(t *testing.T) {
	env := newViewerSettingsEnv(t)
	_, tok := env.session("Ana", "web")

	code, res := env.call("PATCH", "/api/v1/profiles/me/settings", "web", tok, map[string]any{
		"torrentstream": map[string]any{"autoSelect": false, "preferredResolution": "480"},
		"library":       map[string]any{"autoUpdateProgress": false},
	})
	require.Equal(t, 200, code, res)
	// A second patch changes one key of each section; the others stay.
	code, res = env.call("PATCH", "/api/v1/profiles/me/settings", "web", tok, map[string]any{
		"torrentstream": map[string]any{"includeInLibrary": true},
		"library":       map[string]any{"disableAnimeCardTrailers": true},
	})
	require.Equal(t, 200, code, res)
	assert.Equal(t, "480", dataField(t, res, "profile", "torrentstream", "preferredResolution"))
	assert.Equal(t, false, dataField(t, res, "profile", "torrentstream", "autoSelect"))
	assert.Equal(t, true, dataField(t, res, "profile", "torrentstream", "includeInLibrary"))
	assert.Equal(t, false, dataField(t, res, "profile", "library", "autoUpdateProgress"))
	assert.Equal(t, true, dataField(t, res, "profile", "library", "disableAnimeCardTrailers"))
	assert.Equal(t, true, dataField(t, res, "effective", "library", "disableAnimeCardTrailers"))

	// null removes one key (back to the server's value), or the whole section.
	code, res = env.call("PATCH", "/api/v1/profiles/me/settings", "web", tok, map[string]any{"torrentstream": map[string]any{"autoSelect": nil}})
	require.Equal(t, 200, code, res)
	assert.Nil(t, dataField(t, res, "profile", "torrentstream", "autoSelect"))
	assert.Equal(t, "480", dataField(t, res, "profile", "torrentstream", "preferredResolution"))
	code, res = env.call("PATCH", "/api/v1/profiles/me/settings", "web", tok, map[string]any{"torrentstream": nil})
	require.Equal(t, 200, code, res)
	assert.Nil(t, dataField(t, res, "profile", "torrentstream"))

	for _, bad := range []map[string]any{
		{"debrid": map[string]any{"streamPreferredResolution": "4K"}},
		{"debrid": map[string]any{"provider": "realdebrid"}},
		{"debrid": map[string]any{"streamAutoSelect": "yes"}},
		{"torrentstream": "on"},
	} {
		code, res = env.call("PATCH", "/api/v1/profiles/me/settings", "web", tok, bad)
		assert.Equal(t, http.StatusBadRequest, code, "%v: %v", bad, res)
	}

	// Without a profile: refused (enforced: 401 from the middleware).
	code, _ = env.call("PATCH", "/api/v1/profiles/me/settings", "web", "", map[string]any{"debrid": map[string]any{"streamAutoSelect": true}})
	assert.Equal(t, http.StatusUnauthorized, code)
}

// The global settings routes keep working, but a viewer setting saved through them goes to the
// profile, and without a profile it may not change (#101: never the global from a viewer).
func TestGlobalSettingsRoutesKeepViewerSettingsPerProfile(t *testing.T) {
	env := newViewerSettingsEnv(t)
	env.svc.SetEnforced(false) // a request without a profile reaches the routes
	_, tok := env.session("Ana", "web")

	// One field by path.
	code, res := env.call("PATCH", "/api/v1/settings/path", "web", tok, map[string]any{"path": "debrid.streamPreferredResolution", "value": "720"})
	require.Equal(t, 200, code, res)
	code, res = env.call("PATCH", "/api/v1/settings/path", "web", "", map[string]any{"path": "library.showTorrentAvailability", "value": true})
	assert.Equal(t, http.StatusForbidden, code, res)
	assert.Equal(t, "PROFILE_REQUIRED", res["error"])
	global, err := env.app.Database.GetSettings()
	require.NoError(t, err)
	assert.False(t, global.Library.ShowTorrentAvailability)

	// The debrid settings: read and written as the profile's.
	code, res = env.call("GET", "/api/v1/debrid/settings", "web", tok, nil)
	require.Equal(t, 200, code, res)
	assert.Equal(t, "720", dataField(t, res, "streamPreferredResolution"))
	code, res = env.call("PATCH", "/api/v1/debrid/settings", "web", tok, map[string]any{"settings": map[string]any{
		"id": 1, "enabled": true, "provider": "torbox", "streamAutoSelect": true, "streamPreferredResolution": "480", "includeDebridStreamInLibrary": true,
	}})
	require.Equal(t, 200, code, res)
	assert.Equal(t, "480", dataField(t, res, "streamPreferredResolution"))
	stored, _ := env.app.Database.GetDebridSettings()
	assert.Equal(t, "1080", stored.StreamPreferredResolution, "the global value stays")
	assert.False(t, stored.StreamAutoSelect)
	assert.Equal(t, "fake-key-101", stored.ApiKey, "the key stays")
	code, res = env.call("GET", "/api/v1/debrid/settings", "web", "", nil)
	require.Equal(t, 200, code, res)
	assert.Equal(t, "1080", dataField(t, res, "streamPreferredResolution"), "without a profile: the server's")

	// Without a profile: the server's own fields may change, the viewer ones may not.
	code, res = env.call("PATCH", "/api/v1/debrid/settings", "web", "", map[string]any{"settings": map[string]any{
		"id": 1, "enabled": true, "provider": "torbox", "streamPreferredResolution": "480",
	}})
	assert.Equal(t, http.StatusForbidden, code, res)
	assert.Equal(t, "PROFILE_REQUIRED", res["error"])
	code, res = env.call("PATCH", "/api/v1/debrid/settings", "web", tok, map[string]any{"settings": map[string]any{"id": 1, "streamPreferredResolution": "4K"}})
	assert.Equal(t, http.StatusBadRequest, code, res)

	// The torrent streaming settings.
	code, res = env.call("PATCH", "/api/v1/profiles/me/settings", "web", tok, map[string]any{"torrentstream": map[string]any{"includeInLibrary": true, "preferredResolution": "720"}})
	require.Equal(t, 200, code, res)
	code, res = env.call("GET", "/api/v1/torrentstream/settings", "web", tok, nil)
	require.Equal(t, 200, code, res)
	assert.Equal(t, true, dataField(t, res, "includeInLibrary"))
	assert.Equal(t, "720", dataField(t, res, "preferredResolution"))
	code, res = env.call("GET", "/api/v1/torrentstream/settings", "web", "", nil)
	require.Equal(t, 200, code, res)
	assert.Equal(t, false, dataField(t, res, "includeInLibrary"))
	code, res = env.call("PATCH", "/api/v1/torrentstream/settings", "web", "", map[string]any{"settings": map[string]any{"id": 1, "includeInLibrary": true, "autoSelect": true}})
	assert.Equal(t, http.StatusForbidden, code, res)
}

// A new profile starts with the server's values of the viewer settings.
func TestNewProfileStartsWithTheServersViewerSettings(t *testing.T) {
	env := newViewerSettingsEnv(t)
	code, res := env.call("POST", "/api/v1/profiles", "tv", "", map[string]any{"name": "Nueva", "avatarId": "gl-lorelei-01"})
	require.Equal(t, 200, code, res)
	id := dataID(t, res)
	st, err := env.app.ProfilesRuntime.Settings.Get(t.Context(), id)
	require.NoError(t, err)
	require.NotNil(t, st.Debrid)
	assert.Equal(t, "1080", *st.Debrid.StreamPreferredResolution)
	assert.False(t, *st.Debrid.StreamAutoSelect)
	require.NotNil(t, st.Torrentstream)
	assert.True(t, *st.Torrentstream.AutoSelect)
	require.NotNil(t, st.Library)
	assert.True(t, *st.Library.AutoUpdateProgress)

	// Later changes of the server's values don't reach it: it has its own copy.
	stored, _ := env.app.Database.GetDebridSettings()
	stored.StreamPreferredResolution = "480"
	_, err = env.app.Database.UpsertDebridSettings(stored)
	require.NoError(t, err)
	st, err = env.app.ProfilesRuntime.Settings.Get(t.Context(), id)
	require.NoError(t, err)
	assert.Equal(t, "1080", *st.Debrid.StreamPreferredResolution)
}

// "My profile": the name, avatar and PIN change only from the profile's own session.
func TestOwnProfileEdits(t *testing.T) {
	env := newViewerSettingsEnv(t)
	ana, tokA := env.session("Ana", "web")
	bruno, tokB := env.session("Bruno", "tv")

	code, res := env.call("PATCH", "/api/v1/profiles/"+itoa(ana.ID), "web", tokA, map[string]any{"name": "Ana María", "avatarId": "gl-clay-02"})
	require.Equal(t, 200, code, res)
	assert.Equal(t, "Ana María", dataField(t, res, "name"))
	code, res = env.call("PATCH", "/api/v1/profiles/"+itoa(bruno.ID), "web", tokA, map[string]any{"name": "Hacked"})
	assert.Equal(t, http.StatusForbidden, code)
	assert.Equal(t, "PROFILE_NOT_YOURS", res["error"])
	code, res = env.call("PUT", "/api/v1/profiles/"+itoa(bruno.ID)+"/pin", "web", tokA, map[string]any{"pin": "1111"})
	assert.Equal(t, http.StatusForbidden, code)
	assert.Equal(t, "PROFILE_NOT_YOURS", res["error"])
	got, err := env.svc.Get(t.Context(), bruno.ID)
	require.NoError(t, err)
	assert.Equal(t, "Bruno", got.Name)
	assert.False(t, got.HasPin)

	// Setting a first PIN needs nothing else; changing it needs the old one (the web always asks).
	code, res = env.call("PUT", "/api/v1/profiles/"+itoa(bruno.ID)+"/pin", "tv", tokB, map[string]any{"pin": "1234"})
	require.Equal(t, 200, code, res)
	sess, err := env.svc.Select(t.Context(), bruno.ID, "1234", "web-b", "web")
	require.NoError(t, err)
	tokWeb := sess.ProfileToken
	// That session was opened with the PIN just now, but the portal sends the old PIN anyway.
	code, res = env.call("PUT", "/api/v1/profiles/"+itoa(bruno.ID)+"/pin", "web-b", tokWeb, map[string]any{"pin": "5678", "currentPin": "0000"})
	assert.Equal(t, http.StatusForbidden, code)
	assert.Equal(t, "PROFILE_WRONG_PIN", res["error"])
	code, res = env.call("PUT", "/api/v1/profiles/"+itoa(bruno.ID)+"/pin", "web-b", tokWeb, map[string]any{"pin": "5678", "currentPin": "1234"})
	require.Equal(t, 200, code, res)

	// The TV flow needs a session opened with the PIN: one opened before the profile had one
	// doesn't count (the service test covers it), a new one with the PIN does.
	carla, _ := env.session("Carla", "tv-c")
	carlaID := carla.ID
	require.NoError(t, env.svc.SetPin(t.Context(), carlaID, new("2222")))
	sessC, err := env.svc.Select(t.Context(), carlaID, "2222", "tv-c", "tv")
	require.NoError(t, err)
	// The TV flow: entered with the PIN a moment ago, it changes the PIN without the old one.
	code, res = env.call("PUT", "/api/v1/profiles/"+itoa(carlaID)+"/pin", "tv-c", sessC.ProfileToken, map[string]any{"pin": "3333"})
	require.Equal(t, 200, code, res)

	// A forgotten PIN: removing another profile's PIN is still possible (until the admin panel).
	code, res = env.call("PUT", "/api/v1/profiles/"+itoa(carlaID)+"/pin", "web", tokA, map[string]any{"pin": nil})
	require.Equal(t, 200, code, res)
	got, err = env.svc.Get(t.Context(), carlaID)
	require.NoError(t, err)
	assert.False(t, got.HasPin)
}

// The TV's profile screens, as the TV app calls them: create from "Who's watching?" (no session),
// then edit and delete with a session it opens for the profile being edited (with its PIN).
func TestTVProfileScreensStillWork(t *testing.T) {
	env := newViewerSettingsEnv(t)
	env.svc.SetEnforced(true)

	code, res := env.call("POST", "/api/v1/profiles", "tv", "", map[string]any{"name": "Kid", "avatarId": "gl-lorelei-01", "pin": "4321"})
	require.Equal(t, 200, code, res)
	kid := dataID(t, res)

	code, res = env.call("POST", "/api/v1/profiles/"+itoa(kid)+"/select", "tv", "", map[string]any{"pin": "4321"})
	require.Equal(t, 200, code, res)
	tok := dataToken(t, res)
	code, res = env.call("PATCH", "/api/v1/profiles/"+itoa(kid), "tv", tok, map[string]any{"name": "Kiddo"})
	require.Equal(t, 200, code, res)
	code, res = env.call("PATCH", "/api/v1/profiles/"+itoa(kid), "tv", tok, map[string]any{"avatarId": "gl-clay-02"})
	require.Equal(t, 200, code, res)
	// The TV sends only the new PIN (it asked for the old one to open the profile).
	code, res = env.call("PUT", "/api/v1/profiles/"+itoa(kid)+"/pin", "tv", tok, map[string]any{"pin": "8765"})
	require.Equal(t, 200, code, res)
	// The change closed the session: the TV opens a new one to keep editing, then removes the PIN.
	code, res = env.call("POST", "/api/v1/profiles/"+itoa(kid)+"/select", "tv", "", map[string]any{"pin": "8765"})
	require.Equal(t, 200, code, res)
	tok = dataToken(t, res)
	code, res = env.call("PUT", "/api/v1/profiles/"+itoa(kid)+"/pin", "tv", tok, map[string]any{"pin": nil})
	require.Equal(t, 200, code, res)
	code, res = env.call("POST", "/api/v1/profiles/"+itoa(kid)+"/select", "tv", "", nil)
	require.Equal(t, 200, code, res)
	tok = dataToken(t, res)
	code, res = env.call("DELETE", "/api/v1/profiles/"+itoa(kid), "tv", tok, nil)
	require.Equal(t, 200, code, res)
	got, err := env.svc.Get(t.Context(), kid)
	require.NoError(t, err)
	assert.True(t, got.IsDeleted())
	assert.Equal(t, "Kiddo", got.Name)

	// Restoring and deleting from another profile's session still work as before (the owner
	// keeps creating and deleting profiles until accounts exist).
	_, tokOther := env.session("Other", "web")
	code, res = env.call("POST", "/api/v1/profiles/"+itoa(kid)+"/restore", "web", tokOther, nil)
	require.Equal(t, 200, code, res)
	code, res = env.call("DELETE", "/api/v1/profiles/"+itoa(kid), "web", tokOther, nil)
	require.Equal(t, 200, code, res)
}
