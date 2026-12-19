package plugin

import (
	"seanime/internal/database/models"
	"seanime/internal/plugin/prompt"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/goccy/go-json"
	"github.com/stretchr/testify/require"
)

// fakePluginDebridKey is not a real key.
const fakePluginDebridKey = "fake-debrid-key-277-not-for-plugins"

// #277: $app.debrid.getSettings never gives a plugin the debrid API key, only whether one is set.
func TestDebridGetSettingsNeverGivesPluginsTheApiKey(t *testing.T) {
	appCtx := NewAppContext().(*AppContextImpl)
	stored := &models.DebridSettings{BaseModel: models.BaseModel{ID: 1}, Enabled: true, Provider: "torbox", ApiKey: fakePluginDebridKey}
	appCtx.SetModulesPartial(AppContextModules{
		DebridClientRepository: leakyDebridClient{},
		DebridSettings:         func() *models.DebridSettings { return stored },
	})
	vm, obj, scheduler := bindTestDebridWithAppContext(t, appCtx, testDebridExtension(nil))

	var exported map[string]interface{}
	var stringified string
	require.NoError(t, scheduler.Schedule(func() error {
		debridObj := obj.Get("debrid").ToObject(vm)
		fn, ok := goja.AssertFunction(debridObj.Get("getSettings"))
		require.True(t, ok)
		ret, err := fn(debridObj)
		require.NoError(t, err)
		require.NoError(t, vm.Set("settings", ret))
		s, err := vm.RunString("JSON.stringify(settings) + '|' + String(settings.apiKey) + '|' + String(settings.ApiKey)")
		require.NoError(t, err)
		stringified = s.String()
		b, err := json.Marshal(ret.Export())
		require.NoError(t, err)
		return json.Unmarshal(b, &exported)
	}))

	require.NotContains(t, stringified, fakePluginDebridKey, "getSettings gives the plugin the key")
	require.NotContains(t, func() string { b, _ := json.Marshal(exported); return string(b) }(), fakePluginDebridKey)
	require.Equal(t, fakePluginDebridKey, stored.ApiKey, "the stored settings are not changed")
}

// #277: $app.appSettings.get never gives a plugin the debrid API key, and a plugin that saves the
// settings it got (without a key) keeps the stored key; clearApiKey removes it.
func TestAppSettingsNeverGivePluginsTheDebridApiKey(t *testing.T) {
	appCtx, database, ws := newAppSettingsTestContext(t, SettingsActions{})
	seedAppSettings(t, database)
	prev, found := database.GetDebridSettings()
	require.True(t, found)
	next := *prev
	next.ApiKey = fakePluginDebridKey
	_, err := database.UpsertDebridSettings(&next)
	require.NoError(t, err)

	vm, obj, scheduler := bindTestAppSettings(t, appCtx)
	settingsObj := obj.Get("appSettings").ToObject(vm)
	call := func(name string, args ...interface{}) goja.Value {
		t.Helper()
		var ret goja.Value
		from := len(ws.Events())
		require.NoError(t, scheduler.Schedule(func() error {
			fn, ok := goja.AssertFunction(settingsObj.Get(name))
			require.True(t, ok, name)
			values := make([]goja.Value, 0, len(args))
			for _, a := range args {
				values = append(values, vm.ToValue(a))
			}
			var err error
			ret, err = fn(settingsObj, values...)
			return err
		}))
		// Allow the prompt this call asked (the first prompt request after from).
		var request prompt.Request
		require.Eventually(t, func() bool {
			for _, ev := range ws.Events()[from:] {
				if r, ok := ev.Payload.(prompt.Request); ok && ev.Type == prompt.EventRequest {
					request = r
					return true
				}
			}
			return false
		}, time.Second, 10*time.Millisecond, name)
		allowSettingsPrompt(ws, request.ID)
		return ret
	}
	resultJSON := func(ret goja.Value) string {
		t.Helper()
		promise := requirePromiseFulfilled(t, scheduler, ret)
		var out string
		require.NoError(t, scheduler.Schedule(func() error {
			b, err := json.Marshal(promise.Result().Export())
			out = string(b)
			return err
		}))
		return out
	}
	storedKey := func() string {
		s, found := database.GetDebridSettings()
		require.True(t, found)
		return s.ApiKey
	}

	// All settings, and the debrid section by path.
	all := resultJSON(call("get"))
	require.NotContains(t, all, fakePluginDebridKey, "appSettings.get() gives the plugin the key")
	require.Contains(t, all, `"apiKeyConfigured":true`)
	section := resultJSON(call("get", "debrid"))
	require.NotContains(t, section, fakePluginDebridKey)
	key := resultJSON(call("get", "debrid.apiKey"))
	require.NotContains(t, key, fakePluginDebridKey)

	// Save the whole settings it got back, and patch the debrid section: the key is kept.
	var got map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(all), &got))
	_ = resultJSON(call("set", got))
	require.Equal(t, fakePluginDebridKey, storedKey(), "appSettings.set(get()) removed the key")
	_ = resultJSON(call("patch", map[string]interface{}{appSettingsDebridRoot: map[string]interface{}{"provider": "torbox"}}))
	require.Equal(t, fakePluginDebridKey, storedKey(), "appSettings.patch removed the key")
	_ = resultJSON(call("set", "debrid.streamAutoSelect", true))
	require.Equal(t, fakePluginDebridKey, storedKey(), "appSettings.set(path) removed the key")

	// clearApiKey removes it.
	_ = resultJSON(call("set", "debrid.clearApiKey", true))
	require.Empty(t, storedKey(), "clearApiKey did not remove the key")

	// No prompt or other websocket event ever held the key.
	for _, ev := range ws.Events() {
		b, err := json.Marshal(ev)
		require.NoError(t, err)
		require.NotContains(t, string(b), fakePluginDebridKey, "websocket event %q holds the key", ev.Type)
	}
}
