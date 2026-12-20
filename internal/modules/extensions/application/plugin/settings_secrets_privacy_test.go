package plugin

import (
	"bytes"
	databasepkg "seanime/internal/database/db"
	"seanime/internal/database/models"
	"seanime/internal/events"
	"seanime/internal/modules/extensions/application/plugin/prompt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/goccy/go-json"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// None of these are real passwords or keys.
var fakePluginSettingsSecrets = map[string]string{
	"mediaPlayer.vlcPassword":       "fake-vlc-password-288-not-for-plugins",
	"mediaPlayer.vcTranslateApiKey": "fake-translate-key-288-not-for-plugins",
	"torrent.qbittorrentPassword":   "fake-qbittorrent-password-288-not-for-plugins",
	"torrent.transmissionPassword":  "fake-transmission-password-288-not-for-plugins",
	"nakama.hostPassword":           "fake-nakama-host-password-288-not-for-plugins",
	"nakama.remoteServerPassword":   "fake-nakama-remote-password-288-not-for-plugins",
}

const fakePluginNewSecret = "fake-secret-288-from-a-plugin"

func storedPluginSettingsSecrets(t *testing.T, database *databasepkg.Database) map[string]string {
	t.Helper()
	s, err := database.GetSettings()
	require.NoError(t, err)
	return map[string]string{
		"mediaPlayer.vlcPassword":       s.GetMediaPlayer().VlcPassword,
		"mediaPlayer.vcTranslateApiKey": s.GetMediaPlayer().VcTranslateApiKey,
		"torrent.qbittorrentPassword":   s.GetTorrent().QBittorrentPassword,
		"torrent.transmissionPassword":  s.GetTorrent().TransmissionPassword,
		"nakama.hostPassword":           s.GetNakama().HostPassword,
		"nakama.remoteServerPassword":   s.GetNakama().RemoteServerPassword,
	}
}

func seedPluginSettingsSecrets(t *testing.T, database *databasepkg.Database) {
	t.Helper()
	seedAppSettings(t, database)
	prev, err := database.GetSettings()
	require.NoError(t, err)
	next := *prev
	mp, tr, nk := *prev.MediaPlayer, *prev.Torrent, *prev.Nakama
	mp.VlcPassword = fakePluginSettingsSecrets["mediaPlayer.vlcPassword"]
	mp.VcTranslateApiKey = fakePluginSettingsSecrets["mediaPlayer.vcTranslateApiKey"]
	tr.QBittorrentPassword = fakePluginSettingsSecrets["torrent.qbittorrentPassword"]
	tr.TransmissionPassword = fakePluginSettingsSecrets["torrent.transmissionPassword"]
	nk.HostPassword = fakePluginSettingsSecrets["nakama.hostPassword"]
	nk.RemoteServerPassword = fakePluginSettingsSecrets["nakama.remoteServerPassword"]
	next.MediaPlayer, next.Torrent, next.Nakama = &mp, &tr, &nk
	_, err = database.UpsertSettings(&next)
	require.NoError(t, err)
}

// settingsWriter calls $app.appSettings functions and answers their prompts.
type settingsWriter struct {
	t         *testing.T
	ws        *events.MockWSEventManager
	vm        *goja.Runtime
	obj       *goja.Object
	scheduler interface {
		Schedule(func() error) error
	}
	fulfilled func(goja.Value) *goja.Promise
}

func (w *settingsWriter) start(name string, args ...interface{}) goja.Value {
	w.t.Helper()
	var ret goja.Value
	require.NoError(w.t, w.scheduler.Schedule(func() error {
		fn, ok := goja.AssertFunction(w.obj.Get(name))
		require.True(w.t, ok, name)
		values := make([]goja.Value, 0, len(args))
		for _, a := range args {
			values = append(values, w.vm.ToValue(a))
		}
		var err error
		ret, err = fn(w.obj, values...)
		return err
	}))
	return ret
}

// call runs appSettings[name](args...), requires a new prompt (never a cached grant), allows it
// and returns the promise's result as JSON and the prompt.
func (w *settingsWriter) call(name string, args ...interface{}) (string, prompt.Request) {
	w.t.Helper()
	from := len(w.ws.Events())
	ret := w.start(name, args...)
	var request prompt.Request
	require.Eventually(w.t, func() bool {
		for _, ev := range w.ws.Events()[from:] {
			if r, ok := ev.Payload.(prompt.Request); ok && ev.Type == prompt.EventRequest {
				request = r
				return true
			}
		}
		return false
	}, settingsCallDeadline, 5*time.Millisecond, "%s %v: no new prompt (a cached grant)", name, args)
	allowSettingsPrompt(w.ws, request.ID)
	promise := w.fulfilled(ret)
	var out string
	require.NoError(w.t, w.scheduler.Schedule(func() error {
		b, err := json.Marshal(promise.Result().Export())
		out = string(b)
		return err
	}))
	return out, request
}

func newSettingsWriter(t *testing.T, appCtx *AppContextImpl, ws *events.MockWSEventManager) *settingsWriter {
	vm, obj, scheduler := bindTestAppSettings(t, appCtx)
	return &settingsWriter{
		t: t, ws: ws, vm: vm, obj: obj.Get("appSettings").ToObject(vm), scheduler: scheduler,
		fulfilled: func(v goja.Value) *goja.Promise { return requirePromiseFulfilled(t, scheduler, v) },
	}
}

func requireNoPluginSettingsSecret(t *testing.T, s string, msg string) {
	t.Helper()
	for path, secret := range fakePluginSettingsSecrets {
		require.NotContains(t, s, secret, "%s: %s", msg, path)
	}
	require.NotContains(t, s, fakePluginNewSecret, msg)
}

// #288: $app.appSettings.get never gives a plugin the settings' passwords and API keys, only
// whether each is set; saving what it got (set, patch, set by path) keeps the stored ones, and the
// server's own code still gets them.
func TestAppSettingsNeverGivePluginsTheSettingsSecrets(t *testing.T) {
	var savedByServer *models.Settings
	appCtx, database, ws := newAppSettingsTestContext(t, SettingsActions{
		OnSaved: func(s *models.Settings) { savedByServer = s },
	})
	seedPluginSettingsSecrets(t, database)
	w := newSettingsWriter(t, appCtx, ws)

	all, _ := w.call("get")
	requireNoPluginSettingsSecret(t, all, "appSettings.get()")
	for _, s := range models.SecretSettings {
		require.Contains(t, all, `"`+s.ConfiguredPath[strings.Index(s.ConfiguredPath, ".")+1:]+`":true`, s.ConfiguredPath)
	}
	for _, path := range []string{"mediaPlayer", "torrent", "nakama", "mediaPlayer.vlcPassword", "torrent.qbittorrentPassword", "nakama.hostPassword"} {
		got, _ := w.call("get", path)
		requireNoPluginSettingsSecret(t, got, "appSettings.get("+path+")")
	}

	var got map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(all), &got))
	_, request := w.call("set", got)
	require.Equal(t, fakePluginSettingsSecrets, storedPluginSettingsSecrets(t, database), "appSettings.set(get()) removed the secrets")
	require.Equal(t, []string{"no setting changes"}, request.Details, "the ...Configured flags are no setting change")
	require.NotNil(t, savedByServer)
	require.Equal(t, fakePluginSettingsSecrets["mediaPlayer.vcTranslateApiKey"], savedByServer.MediaPlayer.VcTranslateApiKey, "the server's own code lost the key")

	_, _ = w.call("patch", map[string]interface{}{"torrent": map[string]interface{}{"qbittorrentUsername": "admin"}})
	require.Equal(t, fakePluginSettingsSecrets, storedPluginSettingsSecrets(t, database), "appSettings.patch removed the secrets")
	_, _ = w.call("set", "mediaPlayer.vcTranslateModel", "gpt-4o-mini")
	require.Equal(t, fakePluginSettingsSecrets, storedPluginSettingsSecrets(t, database), "appSettings.set(path) removed the secrets")
	_, _ = w.call("set", "nakama", map[string]interface{}{"username": "me"})
	require.Equal(t, fakePluginSettingsSecrets, storedPluginSettingsSecrets(t, database), "appSettings.set(section) removed the secrets")

	for _, ev := range ws.Events() {
		b, err := json.Marshal(ev)
		require.NoError(t, err)
		requireNoPluginSettingsSecret(t, string(b), "websocket event "+ev.Type)
	}
}

// #288: every plugin write of a password or API key (set by path, set of a section, set of the
// whole object, patch) names it in the prompt without its value, asks every time, and the clear
// flags name a removal. The prompts, their websocket events and the log never hold a value.
func TestAppSettingsPromptsNameEverySettingsSecretChange(t *testing.T) {
	var logs lockedLogBuffer
	logger := zerolog.New(&logs).Level(zerolog.TraceLevel)
	appCtx, database, ws := newAppSettingsTestContextWithLogger(t, &logger)
	seedPluginSettingsSecrets(t, database)
	w := newSettingsWriter(t, appCtx, ws)

	for _, secret := range models.SecretSettings {
		section, field, _ := strings.Cut(secret.Path, ".")
		_, clearField, _ := strings.Cut(secret.ClearPath, ".")
		wantNew, wantRemove := secret.Path+" = (new value, hidden)", secret.Path+" = (will be removed)"
		stored := func() string { return storedPluginSettingsSecrets(t, database)[secret.Path] }
		whole := func(k string, v interface{}) map[string]interface{} {
			base, err := appCtx.getSettingsMap()
			require.NoError(t, err)
			base[section].(map[string]interface{})[k] = v
			return base
		}

		for range 2 { // twice: the second write must ask again
			_, r := w.call("set", secret.Path, fakePluginNewSecret)
			require.Equal(t, []string{wantNew}, r.Details)
			require.Equal(t, fakePluginNewSecret, stored())
		}
		_, r := w.call("set", secret.ClearPath, true)
		require.Equal(t, []string{wantRemove}, r.Details)
		require.Empty(t, stored(), secret.ClearPath)

		for range 2 {
			_, r := w.call("set", section, map[string]interface{}{field: fakePluginNewSecret})
			require.Contains(t, r.Details, wantNew)
		}
		require.Equal(t, fakePluginNewSecret, stored())

		for range 2 {
			_, r := w.call("set", whole(field, fakePluginNewSecret))
			require.Contains(t, r.Details, wantNew)
			require.NotContains(t, r.Details, "no setting changes")
			for _, d := range r.Details {
				require.NotContains(t, d, "Configured", "a computed flag shown as a change")
			}
		}
		_, r = w.call("set", whole(clearField, true))
		require.Contains(t, r.Details, wantRemove)
		require.Empty(t, stored())

		for range 2 {
			_, r := w.call("patch", map[string]interface{}{section: map[string]interface{}{field: fakePluginNewSecret}})
			require.Equal(t, []string{wantNew}, r.Details)
		}
		require.Equal(t, fakePluginNewSecret, stored())
		_, r = w.call("patch", map[string]interface{}{section: map[string]interface{}{clearField: true}})
		require.Equal(t, []string{wantRemove}, r.Details)
		require.Empty(t, stored())

		// An empty value keeps the stored one, and says so.
		_, _ = w.call("set", secret.Path, fakePluginNewSecret)
		_, r = w.call("set", secret.Path, "")
		require.Equal(t, []string{secret.Path + " = (empty: the saved value is kept)"}, r.Details)
		require.Equal(t, fakePluginNewSecret, stored())

		// A value that isn't a string is never shown either (the save then fails to decode it).
		from := len(ws.Events())
		ret := w.start("patch", map[string]interface{}{section: map[string]interface{}{field: map[string]interface{}{"x": fakePluginNewSecret + "-nested"}}})
		var request prompt.Request
		require.Eventually(t, func() bool {
			for _, ev := range ws.Events()[from:] {
				if req, ok := ev.Payload.(prompt.Request); ok && ev.Type == prompt.EventRequest {
					request = req
					return true
				}
			}
			return false
		}, settingsCallDeadline, 5*time.Millisecond)
		allowSettingsPrompt(ws, request.ID)
		// Wait for the call to end (its save fails to decode the object) before the next one, so
		// no two settings calls run at once.
		require.Eventually(t, func() bool {
			settled := false
			_ = w.scheduler.Schedule(func() error {
				settled = ret.Export().(*goja.Promise).State() != goja.PromiseStatePending
				return nil
			})
			return settled
		}, settingsCallDeadline, 5*time.Millisecond, "the nested write never ended")
		b, _ := json.Marshal(request)
		require.NotContains(t, string(b), fakePluginNewSecret+"-nested", "the prompt shows a nested value")
	}

	for _, ev := range ws.Events() {
		b, err := json.Marshal(ev)
		require.NoError(t, err)
		require.NotContains(t, string(b), fakePluginNewSecret, "websocket event %q holds a secret", ev.Type)
		requireNoPluginSettingsSecret(t, string(b), "websocket event "+ev.Type)
	}
	require.NotContains(t, logs.String(), fakePluginNewSecret, "the log holds a secret")
	requireNoPluginSettingsSecret(t, logs.String(), "the log")
}

// lockedLogBuffer is a log destination the settings goroutines can write at the same time.
type lockedLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// The second layer: the prompt wording and the "ask every time" rule ignore case for every secret.
func TestSettingsSecretPromptRulesIgnoreCase(t *testing.T) {
	cache := newPromptCache()
	for _, secret := range models.SecretSettings {
		for _, path := range []string{secret.Path, strings.ToUpper(secret.Path), " " + strings.Replace(secret.Path, ".", " . ", 1) + " "} {
			require.Equal(t, secret.Path+" = (new value, hidden)", settingDetail(path, fakePluginNewSecret), path)
		}
		require.Equal(t, secret.Path+" = (will be removed)", settingDetail(strings.ToUpper(secret.ClearPath), true))
		require.Equal(t, secret.Path+" = (new value, hidden)", settingDetail(secret.Path+".x", fakePluginNewSecret))

		section, field, _ := strings.Cut(secret.Path, ".")
		_, clearField, _ := strings.Cut(secret.ClearPath, ".")
		for _, in := range []map[string]interface{}{
			{section: map[string]interface{}{strings.ToUpper(field): fakePluginNewSecret}},
			{strings.ToUpper(section): map[string]interface{}{field: fakePluginNewSecret}},
			{section: map[string]interface{}{clearField: true}},
		} {
			require.Nil(t, promptCacheUnlessSecret(cache, in), "%v", in)
		}
		require.NotNil(t, promptCacheUnlessSecret(cache, map[string]interface{}{section: map[string]interface{}{field: ""}}))
	}
}
