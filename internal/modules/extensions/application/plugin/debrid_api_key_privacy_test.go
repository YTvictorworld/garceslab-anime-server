package plugin

import (
	"bytes"
	"seanime/internal/database/models"
	"seanime/internal/modules/extensions/application/plugin/prompt"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/goccy/go-json"
	"github.com/rs/zerolog"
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

// Review of #277: the settings' JSON hides the debrid API key, so appSettings.set(whole object)
// computed its prompt from a diff that couldn't see a new key or its removal: the prompt said
// "no setting changes", and that grant, cached for 3 minutes, let a second set remove the key
// without asking. Every write of the key (set, set by path, patch) must name it in the prompt,
// without the key, and ask every time.
func TestAppSettingsPromptsNameEveryDebridKeyChange(t *testing.T) {
	appCtx, database, ws := newAppSettingsTestContext(t, SettingsActions{})
	seedAppSettings(t, database)
	prev, found := database.GetDebridSettings()
	require.True(t, found)
	next := *prev
	next.ApiKey = fakePluginDebridKey
	_, err := database.UpsertDebridSettings(&next)
	require.NoError(t, err)
	const newKey = "fake-debrid-key-277-from-a-plugin"
	const wantNewKey, wantRemoveKey = "debrid.apiKey = (new key, hidden)", "debrid.apiKey = (will be removed)"

	vm, obj, scheduler := bindTestAppSettings(t, appCtx)
	settingsObj := obj.Get("appSettings").ToObject(vm)
	// write calls appSettings[name](args...), requires a new prompt (not a cached grant), allows
	// it, waits for the save and returns the prompt's details.
	write := func(name string, args ...interface{}) []string {
		t.Helper()
		from := len(ws.Events())
		var ret goja.Value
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
		var request prompt.Request
		require.Eventually(t, func() bool {
			for _, ev := range ws.Events()[from:] {
				if r, ok := ev.Payload.(prompt.Request); ok && ev.Type == prompt.EventRequest {
					request = r
					return true
				}
			}
			return false
		}, 2*time.Second, 10*time.Millisecond, "%s: changed the debrid key without asking (cached grant)", name)
		allowSettingsPrompt(ws, request.ID)
		_ = requirePromiseFulfilled(t, scheduler, ret)
		b, _ := json.Marshal(request)
		require.NotContains(t, string(b), newKey, "the prompt shows the key")
		require.NotContains(t, string(b), fakePluginDebridKey, "the prompt shows the key")
		return request.Details
	}
	storedKey := func() string {
		s, found := database.GetDebridSettings()
		require.True(t, found)
		return s.ApiKey
	}
	whole := func(debrid map[string]interface{}) map[string]interface{} {
		base, err := appCtx.getSettingsMap()
		require.NoError(t, err)
		section := base[appSettingsDebridRoot].(map[string]interface{})
		for k, v := range debrid {
			section[k] = v
		}
		return base
	}

	// set(whole object): a new key, the same again, then its removal; each asks.
	for range 2 {
		details := write("set", whole(map[string]interface{}{"apiKey": newKey}))
		require.NotContains(t, details, "no setting changes")
		require.Contains(t, details, wantNewKey)
		require.Equal(t, newKey, storedKey())
	}
	details := write("set", whole(map[string]interface{}{"clearApiKey": true}))
	require.NotContains(t, details, "no setting changes")
	require.Contains(t, details, wantRemoveKey)
	require.Empty(t, storedKey())

	// set by path and patch: the key is hidden in the prompt, and each write asks.
	for range 2 {
		require.Equal(t, []string{wantNewKey}, write("set", "debrid.apiKey", newKey))
	}
	require.Equal(t, []string{wantRemoveKey}, write("set", "debrid.clearApiKey", true))
	require.Contains(t, write("set", "debrid", map[string]interface{}{"provider": "torbox", "apiKey": newKey}), wantNewKey)
	for range 2 {
		require.Equal(t, []string{wantNewKey}, write("patch", map[string]interface{}{appSettingsDebridRoot: map[string]interface{}{"apiKey": newKey}}))
	}
	require.Equal(t, newKey, storedKey())
	require.Equal(t, []string{wantRemoveKey}, write("patch", map[string]interface{}{appSettingsDebridRoot: map[string]interface{}{"clearApiKey": true}}))
	require.Empty(t, storedKey())
}

// Second review of #277: the settings are decoded without regard to case, so "debrid.APIKEY" or
// {debrid: {APIKey: …}} set the key while the prompt looked for "apiKey" exactly: the prompt (its
// websocket payload and the trace log of it) showed the key, the grant was cached, and
// "debrid.CLEARAPIKEY" removed the key behind a prompt that said "= true". A key spelled
// differently from its field is now refused before any prompt.
func TestAppSettingsRefuseCaseVariantsOfSettingKeys(t *testing.T) {
	var logs bytes.Buffer
	logger := zerolog.New(&logs).Level(zerolog.TraceLevel)
	appCtx, database, ws := newAppSettingsTestContextWithLogger(t, &logger)
	seedAppSettings(t, database)
	prev, found := database.GetDebridSettings()
	require.True(t, found)
	next := *prev
	next.ApiKey = fakePluginDebridKey
	_, err := database.UpsertDebridSettings(&next)
	require.NoError(t, err)
	const newKey = "fake-debrid-key-277-case-variant"

	vm, obj, scheduler := bindTestAppSettings(t, appCtx)
	settingsObj := obj.Get("appSettings").ToObject(vm)
	base, err := appCtx.getSettingsMap()
	require.NoError(t, err)
	wholeWith := func(debrid map[string]interface{}) map[string]interface{} {
		b, _ := json.Marshal(base)
		var cp map[string]interface{}
		require.NoError(t, json.Unmarshal(b, &cp))
		for k, v := range debrid {
			cp[appSettingsDebridRoot].(map[string]interface{})[k] = v
		}
		return cp
	}

	cases := []struct {
		name string
		fn   string
		args []interface{}
	}{
		{"set by path, upper case", "set", []interface{}{"debrid.APIKEY", newKey}},
		{"set by path, lower case", "set", []interface{}{"debrid.apikey", newKey}},
		{"set by path, clear in upper case", "set", []interface{}{"debrid.CLEARAPIKEY", true}},
		{"set by path, object", "set", []interface{}{"debrid", map[string]interface{}{"APIKey": newKey}}},
		{"set by path, root in upper case", "set", []interface{}{"DEBRID.apiKey", newKey}},
		{"set whole object", "set", []interface{}{wholeWith(map[string]interface{}{"APIKey": newKey})}},
		{"set whole object, clear", "set", []interface{}{wholeWith(map[string]interface{}{"ClearApiKey": true})}},
		{"patch", "patch", []interface{}{map[string]interface{}{appSettingsDebridRoot: map[string]interface{}{"APIKey": newKey}}}},
		{"patch, clear", "patch", []interface{}{map[string]interface{}{appSettingsDebridRoot: map[string]interface{}{"clearapikey": true}}}},
		{"patch, another section", "patch", []interface{}{map[string]interface{}{"torrent": map[string]interface{}{"QBittorrentPassword": "x"}}}},
	}
	for _, tc := range cases {
		// Twice: a refused call never leaves a grant behind.
		for range 2 {
			from := len(ws.Events())
			var ret goja.Value
			require.NoError(t, scheduler.Schedule(func() error {
				fn, ok := goja.AssertFunction(settingsObj.Get(tc.fn))
				require.True(t, ok)
				values := make([]goja.Value, 0, len(tc.args))
				for _, a := range tc.args {
					values = append(values, vm.ToValue(a))
				}
				var err error
				ret, err = fn(settingsObj, values...)
				return err
			}))
			var state goja.PromiseState
			var reason string
			require.Eventually(t, func() bool {
				done := false
				_ = scheduler.Schedule(func() error {
					p := ret.Export().(*goja.Promise)
					state = p.State()
					if state == goja.PromiseStateRejected {
						reason = p.Result().String()
					}
					done = state != goja.PromiseStatePending
					return nil
				})
				if !done {
					// A prompt was asked: allow it, so the test sees what the call would do.
					for _, ev := range ws.Events()[from:] {
						if r, ok := ev.Payload.(prompt.Request); ok && ev.Type == prompt.EventRequest {
							allowSettingsPrompt(ws, r.ID)
						}
					}
				}
				return done
			}, 3*time.Second, 10*time.Millisecond, tc.name)
			require.Equal(t, goja.PromiseStateRejected, state, "%s: a key spelled differently from its field was accepted", tc.name)
			require.Contains(t, reason, "use the exact name", tc.name)
			for _, ev := range ws.Events()[from:] {
				require.NotEqual(t, prompt.EventRequest, ev.Type, "%s: asked a prompt for a refused key", tc.name)
			}
		}
		require.Equal(t, fakePluginDebridKey, func() string { s, _ := database.GetDebridSettings(); return s.ApiKey }(), "%s changed the key", tc.name)
	}

	for _, ev := range ws.Events() {
		b, err := json.Marshal(ev)
		require.NoError(t, err)
		require.NotContains(t, string(b), newKey, "a websocket event holds the key")
	}
	require.NotContains(t, logs.String(), newKey, "the log holds the key")
	require.NotContains(t, logs.String(), fakePluginDebridKey, "the log holds the key")
}

// The second layer: the prompt wording and the "ask every time" rule ignore case too.
func TestDebridKeyPromptRulesIgnoreCase(t *testing.T) {
	const k = "fake-debrid-key-277-layer-two"
	for _, path := range []string{"debrid.apiKey", "debrid.APIKEY", "Debrid.apikey", " debrid . apiKey "} {
		require.Equal(t, "debrid.apiKey = (new key, hidden)", settingDetail(path, k), path)
	}
	require.Equal(t, "debrid.apiKey = (will be removed)", settingDetail("debrid.CLEARAPIKEY", true))
	cache := newPromptCache()
	for _, in := range []map[string]interface{}{
		{"debrid": map[string]interface{}{"APIKEY": k}},
		{"DEBRID": map[string]interface{}{"apiKey": k}},
		{"debrid": map[string]interface{}{"ClearApiKey": true}},
	} {
		require.Nil(t, promptCacheUnlessSecret(cache, in), "%v", in)
	}
	require.NotNil(t, promptCacheUnlessSecret(cache, map[string]interface{}{"debrid": map[string]interface{}{"provider": "torbox"}}))
}
