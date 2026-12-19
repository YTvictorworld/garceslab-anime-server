package models

import (
	stdjson "encoding/json"
	"testing"

	"github.com/goccy/go-json"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeDebridKey is not a real key.
const fakeDebridKey = "fake-debrid-key-277-do-not-send"

// #277: the debrid API key never leaves the server. Every response, websocket event or log line
// that writes the settings as JSON goes through MarshalJSON, with either JSON library.
func TestDebridSettingsJSONNeverHoldsTheApiKey(t *testing.T) {
	s := &DebridSettings{BaseModel: BaseModel{ID: 1}, Enabled: true, Provider: "torbox", ApiKey: fakeDebridKey}

	for name, marshal := range map[string]func(any) ([]byte, error){
		"goccy":  json.Marshal,
		"stdlib": stdjson.Marshal,
	} {
		for kind, v := range map[string]any{"pointer": s, "value": *s, "in a struct": struct{ D *DebridSettings }{s}} {
			b, err := marshal(v)
			require.NoError(t, err, name, kind)
			assert.NotContains(t, string(b), fakeDebridKey, "%s/%s", name, kind)
			assert.NotContains(t, string(b), `"apiKey"`, "%s/%s", name, kind)
			assert.Contains(t, string(b), `"apiKeyConfigured":true`, "%s/%s", name, kind)
		}
	}
	assert.Equal(t, fakeDebridKey, s.ApiKey, "marshalling never changes the settings")

	empty, err := json.Marshal(&DebridSettings{Provider: "torbox"})
	require.NoError(t, err)
	assert.Contains(t, string(empty), `"apiKeyConfigured":false`)
}

// A client still sends the key to save it: reading JSON keeps apiKey and clearApiKey.
func TestDebridSettingsJSONStillReadsTheApiKey(t *testing.T) {
	var s DebridSettings
	require.NoError(t, json.Unmarshal([]byte(`{"provider":"torbox","apiKey":"new-key","clearApiKey":true}`), &s))
	assert.Equal(t, "new-key", s.ApiKey)
	assert.True(t, s.ClearApiKey)
}

func TestDebridSettingsForClient(t *testing.T) {
	assert.Nil(t, (*DebridSettings)(nil).ForClient())

	s := &DebridSettings{Provider: "torbox", ApiKey: fakeDebridKey, ClearApiKey: true}
	c := s.ForClient()
	assert.Empty(t, c.ApiKey)
	assert.True(t, c.ApiKeyConfigured)
	assert.False(t, c.ClearApiKey)
	assert.Equal(t, "torbox", c.Provider)
	assert.Equal(t, fakeDebridKey, s.ApiKey, "the stored settings are not changed")

	assert.False(t, (&DebridSettings{}).ForClient().ApiKeyConfigured)
}

func TestDebridSettingsKeepStoredApiKey(t *testing.T) {
	prev := &DebridSettings{ApiKey: fakeDebridKey}

	keep := &DebridSettings{Provider: "torbox"}
	keep.KeepStoredApiKey(prev)
	assert.Equal(t, fakeDebridKey, keep.ApiKey, "an empty key keeps the stored one")
	assert.True(t, keep.ApiKeyConfigured)

	replace := &DebridSettings{ApiKey: "new-key"}
	replace.KeepStoredApiKey(prev)
	assert.Equal(t, "new-key", replace.ApiKey, "a new key replaces it")

	clear := &DebridSettings{ApiKey: "", ClearApiKey: true}
	clear.KeepStoredApiKey(prev)
	assert.Empty(t, clear.ApiKey, "clearApiKey removes it")
	assert.False(t, clear.ClearApiKey)
	assert.False(t, clear.ApiKeyConfigured)

	clearWithKey := &DebridSettings{ApiKey: "ignored", ClearApiKey: true}
	clearWithKey.KeepStoredApiKey(prev)
	assert.Empty(t, clearWithKey.ApiKey)

	first := &DebridSettings{}
	first.KeepStoredApiKey(nil)
	assert.Empty(t, first.ApiKey)

	assert.Equal(t, fakeDebridKey, prev.ApiKey, "prev is never changed")
}
