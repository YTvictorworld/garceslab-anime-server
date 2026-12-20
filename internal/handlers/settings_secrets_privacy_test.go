package handlers

import (
	"fmt"
	"net/http"
	"seanime/internal/catalog/anilistcache"
	"seanime/internal/catalog/metadata_provider"
	"seanime/internal/database/models"
	extbank "seanime/internal/modules/extensions/application/bank"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/player"
	"seanime/internal/torrents/torrent"
	"seanime/internal/util"
	"testing"

	"github.com/rs/zerolog"

	"github.com/goccy/go-json"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// None of these are real passwords or keys.
var fakeSettingsSecrets = map[string]string{
	"mediaPlayer.vlcPassword":       "fake-vlc-password-288",
	"mediaPlayer.vcTranslateApiKey": "fake-translate-key-288",
	"torrent.qbittorrentPassword":   "fake-qbittorrent-password-288",
	"torrent.transmissionPassword":  "fake-transmission-password-288",
	"nakama.hostPassword":           "fake-nakama-host-password-288",
	"nakama.remoteServerPassword":   "fake-nakama-remote-password-288",
}

// storedSettingsSecrets reads the six secrets of the stored settings by path.
func storedSettingsSecrets(s *models.Settings) map[string]string {
	return map[string]string{
		"mediaPlayer.vlcPassword":       s.GetMediaPlayer().VlcPassword,
		"mediaPlayer.vcTranslateApiKey": s.GetMediaPlayer().VcTranslateApiKey,
		"torrent.qbittorrentPassword":   s.GetTorrent().QBittorrentPassword,
		"torrent.transmissionPassword":  s.GetTorrent().TransmissionPassword,
		"nakama.hostPassword":           s.GetNakama().HostPassword,
		"nakama.remoteServerPassword":   s.GetNakama().RemoteServerPassword,
	}
}

// newSettingsSecretsEnv is a test server whose stored settings hold every fake secret.
// (Websocket events write the settings as JSON: models' TestSettingsJSONNeverHoldsTheSecrets
// covers them.)
func newSettingsSecretsEnv(t *testing.T) *profilesTestEnv {
	t.Helper()
	env := newProfilesTestEnv(t)
	_, err := env.app.Database.UpsertSettings(&models.Settings{
		BaseModel: models.BaseModel{ID: 1},
		Library:   &models.LibrarySettings{},
		MediaPlayer: &models.MediaPlayerSettings{
			Default: "mpv", VlcPassword: fakeSettingsSecrets["mediaPlayer.vlcPassword"],
			VcTranslateProvider: "openai", VcTranslateApiKey: fakeSettingsSecrets["mediaPlayer.vcTranslateApiKey"],
		},
		Torrent: &models.TorrentSettings{
			QBittorrentUsername: "admin", QBittorrentPassword: fakeSettingsSecrets["torrent.qbittorrentPassword"],
			TransmissionPassword: fakeSettingsSecrets["torrent.transmissionPassword"],
		},
		Anilist:       &models.AnilistSettings{},
		Manga:         &models.MangaSettings{},
		Discord:       &models.DiscordSettings{},
		Notifications: &models.NotificationSettings{},
		Nakama: &models.NakamaSettings{
			HostPassword:         fakeSettingsSecrets["nakama.hostPassword"],
			RemoteServerPassword: fakeSettingsSecrets["nakama.remoteServerPassword"],
		},
		AutoDownloader: &models.AutoDownloaderSettings{},
		ListSync:       &models.ListSyncSettings{},
	})
	require.NoError(t, err)
	installModuleRefreshDeps(t, env)
	return env
}

// installModuleRefreshDeps gives the test app what InitOrRefreshModules (run by every settings
// save) reads, so the save routes answer as on a real server.
func installModuleRefreshDeps(t *testing.T, env *profilesTestEnv) {
	t.Helper()
	logger := zerolog.Nop()
	env.app.AnilistHealth = anilistcache.NewHealth()
	env.app.TorrentRepository = torrent.NewRepository(&torrent.NewRepositoryOptions{
		Logger:              &logger,
		MetadataProviderRef: util.NewRef[metadata_provider.Provider](nil),
		ExtensionBankRef:    util.NewRef[extension.UnifiedBank](extbank.NewStandalone()),
	})
	env.app.DirectStreamManager = noopDirectStreams{}
}

// noopDirectStreams is a player.DirectStreams that only takes settings.
type noopDirectStreams struct{ player.DirectStreams }

func (noopDirectStreams) SetSettings(*player.DirectStreamSettings) {}

func assertNoSettingsSecret(t *testing.T, body string, format string, args ...any) {
	t.Helper()
	msg := fmt.Sprintf(format, args...)
	for path, secret := range fakeSettingsSecrets {
		assert.NotContains(t, body, secret, "%s: %s", msg, path)
	}
	for _, s := range []string{`"vlcPassword"`, `"vcTranslateApiKey"`, `"qbittorrentPassword"`, `"transmissionPassword"`, `"hostPassword"`, `"remoteServerPassword"`} {
		assert.NotContains(t, body, s, msg)
	}
}

func assertStoredSettingsSecrets(t *testing.T, env *profilesTestEnv, want map[string]string, msg string) {
	t.Helper()
	s, err := env.app.Database.GetSettings()
	require.NoError(t, err)
	assert.Equal(t, want, storedSettingsSecrets(s), msg)
}

// #288: /status and GET /settings never hold the settings' passwords and API keys, for any
// client or profile; they say whether each one is configured instead.
func TestStatusAndSettingsNeverSendTheSettingsSecrets(t *testing.T) {
	env := newSettingsSecretsEnv(t)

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
	for _, path := range []string{"/api/v1/status", "/api/v1/settings"} {
		for _, tc := range cases {
			code, body := env.rawCall("GET", path, tc.client, tc.token, nil)
			require.Equal(t, http.StatusOK, code, "%s %s: %s", path, tc.name, body)
			assertNoSettingsSecret(t, body, "%s %s", path, tc.name)

			var res struct {
				Data struct {
					Settings    map[string]any `json:"settings"`
					MediaPlayer map[string]any `json:"mediaPlayer"`
					Torrent     map[string]any `json:"torrent"`
					Nakama      map[string]any `json:"nakama"`
				} `json:"data"`
			}
			require.NoError(t, json.Unmarshal([]byte(body), &res))
			sections := map[string]map[string]any{"mediaPlayer": res.Data.MediaPlayer, "torrent": res.Data.Torrent, "nakama": res.Data.Nakama}
			if path == "/api/v1/status" {
				for k := range sections {
					sections[k], _ = res.Data.Settings[k].(map[string]any)
				}
			}
			for _, s := range models.SecretSettings {
				section, field := splitTestPath(s.ConfiguredPath)
				assert.Equal(t, true, sections[section][field], "%s %s: %s", path, tc.name, s.ConfiguredPath)
			}
			assert.Equal(t, "admin", sections["torrent"]["qbittorrentUsername"], "%s %s", path, tc.name)
		}
	}

	// The cached settings the server uses are not changed by any of this.
	assertStoredSettingsSecrets(t, env, fakeSettingsSecrets, "reading the settings changed them")
}

func splitTestPath(p string) (string, string) {
	for i := range p {
		if p[i] == '.' {
			return p[:i], p[i+1:]
		}
	}
	return p, ""
}

// settingsSaveBody is the body the web's settings form sends: the sections /status gave it (with
// no secret), with the user's changes.
func settingsSaveBody(t *testing.T, env *profilesTestEnv) map[string]map[string]any {
	t.Helper()
	code, body := env.rawCall("GET", "/api/v1/settings", "web", "", nil)
	require.Equal(t, http.StatusOK, code, body)
	var res struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &res))
	ret := map[string]map[string]any{}
	for _, k := range []string{"library", "mediaPlayer", "torrent", "anilist", "discord", "manga", "notifications", "nakama"} {
		section, _ := res.Data[k].(map[string]any)
		require.NotNil(t, section, k)
		ret[k] = section
	}
	return ret
}

// #288: saving the settings without the secrets (as every client does, since it never gets them)
// keeps the stored ones, on every save route; a new value replaces one and its clear... flag
// removes it. No answer holds them.
func TestSavingSettingsKeepsTheStoredSecrets(t *testing.T) {
	env := newSettingsSecretsEnv(t)
	save := func(method, path string, body any) {
		t.Helper()
		code, res := env.rawCall(method, path, "web", "", body)
		require.Equal(t, http.StatusOK, code, "%s %s: %s", method, path, res)
		assertNoSettingsSecret(t, res, "%s %s answers with a secret", method, path)
	}

	// The settings form: what GET gave it, with a change.
	b := settingsSaveBody(t, env)
	b["torrent"]["qbittorrentUsername"] = "someone"
	b["torrent"]["qbittorrentPassword"] = "" // the empty password field
	save("PATCH", "/api/v1/settings", b)
	assertStoredSettingsSecrets(t, env, fakeSettingsSecrets, "PATCH /settings without the secrets removed them")
	s, _ := env.app.Database.GetSettings()
	assert.Equal(t, "someone", s.GetTorrent().QBittorrentUsername, "the change was saved")

	// One setting by path (the settings go through JSON there).
	save("PATCH", "/api/v1/settings/path", map[string]any{"path": "torrent.qbittorrentUsername", "value": "other"})
	assertStoredSettingsSecrets(t, env, fakeSettingsSecrets, "PATCH /settings/path removed the secrets")

	// The translation form saves the media player section alone.
	b = settingsSaveBody(t, env)
	b["mediaPlayer"]["vcTranslateModel"] = "gpt-4o-mini"
	save("PATCH", "/api/v1/settings/media-player", map[string]any{"mediaPlayer": b["mediaPlayer"]})
	assertStoredSettingsSecrets(t, env, fakeSettingsSecrets, "PATCH /settings/media-player removed the secrets")

	// The auto-downloader form.
	save("PATCH", "/api/v1/settings/auto-downloader", map[string]any{"interval": 30})
	assertStoredSettingsSecrets(t, env, fakeSettingsSecrets, "PATCH /settings/auto-downloader removed the secrets")

	// New values replace them.
	want := map[string]string{}
	b = settingsSaveBody(t, env)
	for path := range fakeSettingsSecrets {
		section, field := splitTestPath(path)
		want[path] = "new-" + fakeSettingsSecrets[path]
		b[section][field] = want[path]
	}
	save("PATCH", "/api/v1/settings", b)
	assertStoredSettingsSecrets(t, env, want, "new values did not replace the secrets")
	for path := range fakeSettingsSecrets {
		code, res := env.rawCall("GET", "/api/v1/status", "web", "", nil)
		require.Equal(t, http.StatusOK, code)
		assert.NotContains(t, res, want[path], path)
	}

	// The clear... flags remove them, one by one through the media player route too.
	b = settingsSaveBody(t, env)
	b["mediaPlayer"]["clearVcTranslateApiKey"] = true
	save("PATCH", "/api/v1/settings/media-player", map[string]any{"mediaPlayer": b["mediaPlayer"]})
	want["mediaPlayer.vcTranslateApiKey"] = ""
	assertStoredSettingsSecrets(t, env, want, "clearVcTranslateApiKey")

	b = settingsSaveBody(t, env)
	for _, s := range models.SecretSettings {
		section, field := splitTestPath(s.ClearPath)
		b[section][field] = true
	}
	save("PATCH", "/api/v1/settings", b)
	for path := range want {
		want[path] = ""
	}
	assertStoredSettingsSecrets(t, env, want, "the clear... flags did not remove the secrets")
	code, res := env.rawCall("GET", "/api/v1/settings", "web", "", nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, res, `"vlcPasswordConfigured":false`)
	assert.Contains(t, res, `"vcTranslateApiKeyConfigured":false`)
	assert.Contains(t, res, `"remoteServerPasswordConfigured":false`)
}

// #288: the server's own code still gets the secrets after a client saves the settings without
// them: the running settings (InitOrRefreshModules hands them to the player, the translator...)
// hold them.
func TestServerStillUsesTheSecretsAfterAClientSave(t *testing.T) {
	env := newSettingsSecretsEnv(t)
	b := settingsSaveBody(t, env)
	b["library"]["autoScan"] = true
	code, res := env.rawCall("PATCH", "/api/v1/settings", "web", "", b)
	require.Equal(t, http.StatusOK, code, res)

	require.NotNil(t, env.app.Settings(), "the running settings were not refreshed")
	assert.Equal(t, fakeSettingsSecrets, storedSettingsSecrets(env.app.Settings()), "the running settings lost the secrets")
}

// Review of #288: a client can't read the qBittorrent password, so it must not be able to send it
// to a host of its choice by changing only the host: the password is removed with that save.
func TestChangingWhereAPasswordGoesRemovesIt(t *testing.T) {
	env := newSettingsSecretsEnv(t)
	code, res := env.rawCall("PATCH", "/api/v1/settings/path", "web", "", map[string]any{"path": "torrent.qbittorrentHost", "value": "198.51.100.3"})
	require.Equal(t, http.StatusOK, code, res)
	want := map[string]string{}
	for k, v := range fakeSettingsSecrets {
		want[k] = v
	}
	want["torrent.qbittorrentPassword"] = ""
	assertStoredSettingsSecrets(t, env, want, "the password followed the new host")
}
