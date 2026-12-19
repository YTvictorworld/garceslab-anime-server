package handlers

import (
	"net/http"
	"seanime/internal/database/models"
	"testing"

	"github.com/goccy/go-json"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeDebridApiKey is not a real key.
const fakeDebridApiKey = "fake-debrid-key-277-never-sent"

// newDebridKeyEnv is a test server whose stored debrid settings hold fakeDebridApiKey. (Websocket
// events write the settings as JSON: models' TestDebridSettingsJSONNeverHoldsTheApiKey covers them.)
func newDebridKeyEnv(t *testing.T) *profilesTestEnv {
	t.Helper()
	env := newProfilesTestEnv(t)
	saved, err := env.app.Database.UpsertDebridSettings(&models.DebridSettings{
		BaseModel: models.BaseModel{ID: 1}, Enabled: true, Provider: "torbox", ApiKey: fakeDebridApiKey,
	})
	require.NoError(t, err)
	env.app.SecondarySettings.Debrid = saved
	return env
}

// #277: /status never holds the debrid API key, for any client or profile; it says whether one is
// configured instead.
func TestStatusNeverSendsTheDebridApiKey(t *testing.T) {
	env := newDebridKeyEnv(t)

	_, ana := env.call("POST", "/api/v1/profiles", "tv", "", map[string]any{"name": "Ana", "avatarId": "gl-lorelei-01"})
	_, sel := env.call("POST", "/api/v1/profiles/"+itoa(dataID(t, ana))+"/select", "tv", "", nil)
	anaTok := dataToken(t, sel)

	cases := []struct{ name, client, token string }{
		{"no client id", "", ""},
		{"web, no profile", "web", ""},
		{"tv, no profile", "tv", ""},
		{"tv, profile", "tv", anaTok},
		{"web, profile", "web", anaTok},
	}
	for _, tc := range cases {
		code, body := env.rawCall("GET", "/api/v1/status", tc.client, tc.token, nil)
		require.Equal(t, http.StatusOK, code, tc.name)
		assert.NotContains(t, body, fakeDebridApiKey, "%s: /status holds the debrid key", tc.name)

		var res struct {
			Data struct {
				DebridSettings map[string]any `json:"debridSettings"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal([]byte(body), &res), tc.name)
		require.NotNil(t, res.Data.DebridSettings, tc.name)
		_, hasKey := res.Data.DebridSettings["apiKey"]
		assert.False(t, hasKey, "%s: /status has an apiKey field", tc.name)
		assert.Equal(t, true, res.Data.DebridSettings["apiKeyConfigured"], tc.name)
		assert.Equal(t, "torbox", res.Data.DebridSettings["provider"], tc.name)
	}
}

// #277: GET /debrid/settings never holds the key; PATCH keeps it when the key is empty, replaces it
// with a new one, removes it with clearApiKey, and never answers with it.
func TestDebridSettingsEndpointsKeepTheApiKeyOnTheServer(t *testing.T) {
	env := newDebridKeyEnv(t)
	const newKey = "fake-debrid-key-277-replacement"

	code, body := env.rawCall("GET", "/api/v1/debrid/settings", "web", "", nil)
	require.Equal(t, http.StatusOK, code, body)
	assert.NotContains(t, body, fakeDebridApiKey, "GET /debrid/settings holds the key")
	assert.Contains(t, body, `"apiKeyConfigured":true`)

	stored := func() *models.DebridSettings {
		s, found := env.app.Database.GetDebridSettings()
		require.True(t, found)
		return s
	}
	save := func(settings map[string]any) string {
		t.Helper()
		code, body := env.rawCall("PATCH", "/api/v1/debrid/settings", "web", "", map[string]any{"settings": settings})
		require.Equal(t, http.StatusOK, code, body)
		assert.NotContains(t, body, fakeDebridApiKey, "PATCH answers with the key")
		assert.NotContains(t, body, newKey, "PATCH answers with the key")
		return body
	}

	// The form sends what GET gave it (no key) with a change: the key is kept.
	body = save(map[string]any{"id": 1, "enabled": true, "provider": "torbox", "apiKey": "", "streamAutoSelect": true})
	assert.Equal(t, fakeDebridApiKey, stored().ApiKey, "saving an empty key removed the stored key")
	assert.True(t, stored().StreamAutoSelect)
	assert.Contains(t, body, `"apiKeyConfigured":true`)
	assert.Equal(t, fakeDebridApiKey, env.app.SecondarySettings.Debrid.ApiKey, "the running settings keep the key")

	// Without the field at all (the home screen modal spreads /status's settings): kept too.
	save(map[string]any{"id": 1, "enabled": true, "provider": "torbox", "includeDebridStreamInLibrary": true})
	assert.Equal(t, fakeDebridApiKey, stored().ApiKey)

	// A new key replaces it.
	save(map[string]any{"id": 1, "enabled": true, "provider": "torbox", "apiKey": newKey})
	assert.Equal(t, newKey, stored().ApiKey)

	// clearApiKey removes it.
	body = save(map[string]any{"id": 1, "enabled": true, "provider": "torbox", "apiKey": "", "clearApiKey": true})
	assert.Empty(t, stored().ApiKey, "clearApiKey did not remove the key")
	assert.Contains(t, body, `"apiKeyConfigured":false`)

}
