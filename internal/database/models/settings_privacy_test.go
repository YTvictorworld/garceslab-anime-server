package models

import (
	stdjson "encoding/json"
	"strings"
	"testing"

	"github.com/goccy/go-json"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// None of these are real passwords or keys.
const (
	fakeVlcPassword          = "fake-vlc-password-288-do-not-send"
	fakeTranslateApiKey      = "fake-translate-key-288-do-not-send"
	fakeQBittorrentPassword  = "fake-qbittorrent-password-288-do-not-send"
	fakeTransmissionPassword = "fake-transmission-password-288-do-not-send"
	fakeNakamaHostPassword   = "fake-nakama-host-password-288-do-not-send"
	fakeNakamaRemotePassword = "fake-nakama-remote-password-288-do-not-send"
)

var fakeSettingsSecrets = []string{fakeVlcPassword, fakeTranslateApiKey, fakeQBittorrentPassword, fakeTransmissionPassword, fakeNakamaHostPassword, fakeNakamaRemotePassword}

func settingsWithFakeSecrets() *Settings {
	return &Settings{
		BaseModel: BaseModel{ID: 1},
		Library:   &LibrarySettings{LibraryPath: "/anime"},
		MediaPlayer: &MediaPlayerSettings{
			Default: "mpv", VlcUsername: "vlc", VlcPassword: fakeVlcPassword,
			VcTranslate: true, VcTranslateProvider: "openai", VcTranslateApiKey: fakeTranslateApiKey,
		},
		Torrent: &TorrentSettings{
			QBittorrentUsername: "admin", QBittorrentPassword: fakeQBittorrentPassword,
			TransmissionUsername: "admin", TransmissionPassword: fakeTransmissionPassword,
		},
		Nakama: &NakamaSettings{
			Username: "me", HostPassword: fakeNakamaHostPassword,
			RemoteServerURL: "http://192.0.2.1", RemoteServerPassword: fakeNakamaRemotePassword,
		},
	}
}

// #288: the settings' passwords and API keys never leave the server. Every response, websocket
// event or log line that writes the settings as JSON goes through the sections' MarshalJSON, with
// either JSON library, from a pointer, a value or inside another struct.
func TestSettingsJSONNeverHoldsTheSecrets(t *testing.T) {
	s := settingsWithFakeSecrets()

	for name, marshal := range map[string]func(any) ([]byte, error){
		"goccy":  json.Marshal,
		"stdlib": stdjson.Marshal,
	} {
		for kind, v := range map[string]any{
			"settings":           s,
			"settings value":     *s,
			"in a struct":        struct{ S *Settings }{s},
			"media player value": *s.MediaPlayer,
			"torrent value":      *s.Torrent,
			"nakama value":       *s.Nakama,
		} {
			b, err := marshal(v)
			require.NoError(t, err, name, kind)
			for _, secret := range fakeSettingsSecrets {
				assert.NotContains(t, string(b), secret, "%s/%s", name, kind)
			}
			for _, field := range []string{`"vlcPassword"`, `"vcTranslateApiKey"`, `"qbittorrentPassword"`, `"transmissionPassword"`, `"hostPassword"`, `"remoteServerPassword"`} {
				assert.NotContains(t, string(b), field, "%s/%s", name, kind)
			}
		}

		b, err := marshal(s)
		require.NoError(t, err)
		for _, flag := range []string{"vlcPasswordConfigured", "vcTranslateApiKeyConfigured", "qbittorrentPasswordConfigured", "transmissionPasswordConfigured", "hostPasswordConfigured", "remoteServerPasswordConfigured"} {
			assert.Contains(t, string(b), `"`+flag+`":true`, name)
		}
		assert.Contains(t, string(b), `"vlcUsername":"vlc"`, "the other fields are still written")
		assert.Contains(t, string(b), `"remoteServerURL":"http://192.0.2.1"`)
	}
	assert.Equal(t, settingsWithFakeSecrets(), s, "marshalling never changes the settings")

	empty, err := json.Marshal(&Settings{MediaPlayer: &MediaPlayerSettings{}, Torrent: &TorrentSettings{}, Nakama: &NakamaSettings{}})
	require.NoError(t, err)
	assert.Contains(t, string(empty), `"vlcPasswordConfigured":false`)
	assert.Contains(t, string(empty), `"hostPasswordConfigured":false`)
}

// A client still sends a secret to save it: reading JSON keeps the secrets and the clear flags.
func TestSettingsJSONStillReadsTheSecrets(t *testing.T) {
	var s Settings
	require.NoError(t, json.Unmarshal([]byte(`{
		"mediaPlayer": {"vlcPassword": "a", "vcTranslateApiKey": "b", "clearVlcPassword": true, "clearVcTranslateApiKey": true},
		"torrent": {"qbittorrentPassword": "c", "transmissionPassword": "d", "clearQbittorrentPassword": true, "clearTransmissionPassword": true},
		"nakama": {"hostPassword": "e", "remoteServerPassword": "f", "clearHostPassword": true, "clearRemoteServerPassword": true}
	}`), &s))
	assert.Equal(t, "a", s.MediaPlayer.VlcPassword)
	assert.Equal(t, "b", s.MediaPlayer.VcTranslateApiKey)
	assert.Equal(t, "c", s.Torrent.QBittorrentPassword)
	assert.Equal(t, "d", s.Torrent.TransmissionPassword)
	assert.Equal(t, "e", s.Nakama.HostPassword)
	assert.Equal(t, "f", s.Nakama.RemoteServerPassword)
	assert.True(t, s.MediaPlayer.ClearVlcPassword && s.MediaPlayer.ClearVcTranslateApiKey)
	assert.True(t, s.Torrent.ClearQBittorrentPassword && s.Torrent.ClearTransmissionPassword)
	assert.True(t, s.Nakama.ClearHostPassword && s.Nakama.ClearRemoteServerPassword)
}

func TestSettingsForClient(t *testing.T) {
	assert.Nil(t, (*Settings)(nil).ForClient())

	s := settingsWithFakeSecrets()
	c := s.ForClient()
	b, err := json.Marshal(struct {
		M *MediaPlayerSettings
		T *TorrentSettings
		N *NakamaSettings
	}{c.MediaPlayer, c.Torrent, c.Nakama})
	require.NoError(t, err)
	assert.Empty(t, c.MediaPlayer.VlcPassword+c.MediaPlayer.VcTranslateApiKey+c.Torrent.QBittorrentPassword+c.Torrent.TransmissionPassword+c.Nakama.HostPassword+c.Nakama.RemoteServerPassword, string(b))
	assert.True(t, c.MediaPlayer.VlcPasswordConfigured && c.MediaPlayer.VcTranslateApiKeyConfigured)
	assert.True(t, c.Torrent.QBittorrentPasswordConfigured && c.Torrent.TransmissionPasswordConfigured)
	assert.True(t, c.Nakama.HostPasswordConfigured && c.Nakama.RemoteServerPasswordConfigured)
	assert.Equal(t, "admin", c.Torrent.QBittorrentUsername)
	assert.Equal(t, settingsWithFakeSecrets(), s, "the stored settings are not changed")

	// A copy for a client, copied again (as the profiles' effective settings do through JSON),
	// still says the secrets are configured.
	var again Settings
	raw, err := json.Marshal(c)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &again))
	assert.True(t, again.ForClient().MediaPlayer.VlcPasswordConfigured)

	assert.False(t, (&Settings{MediaPlayer: &MediaPlayerSettings{}}).ForClient().MediaPlayer.VlcPasswordConfigured)
}

// The save rules: an empty secret keeps the stored one, a new one replaces it, a clear flag
// removes it; a missing section keeps them too, and the stored settings are never changed.
func TestSettingsKeepStoredSecrets(t *testing.T) {
	prev := settingsWithFakeSecrets()

	// A client's save: no secret at all, with the flags it got back.
	next := settingsWithFakeSecrets().ForClient()
	next.MediaPlayer = new(*next.MediaPlayer)
	next.Torrent = new(*next.Torrent)
	next.Nakama = nil // a save without the section
	next.KeepStoredSecrets(prev)
	assert.Equal(t, fakeVlcPassword, next.MediaPlayer.VlcPassword)
	assert.Equal(t, fakeTranslateApiKey, next.MediaPlayer.VcTranslateApiKey)
	assert.Equal(t, fakeQBittorrentPassword, next.Torrent.QBittorrentPassword)
	assert.Equal(t, fakeTransmissionPassword, next.Torrent.TransmissionPassword)
	require.NotNil(t, next.Nakama)
	assert.Equal(t, fakeNakamaHostPassword, next.Nakama.HostPassword)
	assert.Equal(t, fakeNakamaRemotePassword, next.Nakama.RemoteServerPassword)

	// New values and clear flags.
	next = &Settings{
		MediaPlayer: &MediaPlayerSettings{VlcPassword: "new", ClearVcTranslateApiKey: true, VcTranslateApiKeyConfigured: true},
		Torrent:     &TorrentSettings{ClearQBittorrentPassword: true, QBittorrentPassword: "ignored when cleared"},
		Nakama:      &NakamaSettings{ClearHostPassword: true, RemoteServerURL: "http://192.0.2.1"}, // same server: its passcode stays
	}
	next.KeepStoredSecrets(prev)
	assert.Equal(t, "new", next.MediaPlayer.VlcPassword)
	assert.Empty(t, next.MediaPlayer.VcTranslateApiKey)
	assert.False(t, next.MediaPlayer.VcTranslateApiKeyConfigured, "a removed key is not configured")
	assert.False(t, next.MediaPlayer.ClearVcTranslateApiKey, "the clear flag is not kept")
	assert.Empty(t, next.Torrent.QBittorrentPassword)
	assert.Equal(t, fakeTransmissionPassword, next.Torrent.TransmissionPassword)
	assert.Empty(t, next.Nakama.HostPassword)
	assert.Equal(t, fakeNakamaRemotePassword, next.Nakama.RemoteServerPassword)

	assert.Equal(t, settingsWithFakeSecrets(), prev, "the stored settings are not changed")

	// Nothing stored, nothing sent: nothing.
	empty := &Settings{MediaPlayer: &MediaPlayerSettings{}}
	empty.KeepStoredSecrets(nil)
	assert.Empty(t, empty.MediaPlayer.VlcPassword)
	assert.Nil(t, empty.Nakama)
}

// SecretSettings lists exactly the settings fields that ForClient hides, by their JSON names.
func TestSecretSettingsMatchTheJSON(t *testing.T) {
	b, err := json.Marshal(settingsWithFakeSecrets())
	require.NoError(t, err)
	var raw map[string]any
	require.NoError(t, json.Unmarshal(b, &raw))
	for _, s := range SecretSettings {
		section, field, _ := strings.Cut(s.ConfiguredPath, ".")
		sec, ok := raw[section].(map[string]any)
		require.True(t, ok, s.Path)
		assert.Equal(t, true, sec[field], s.ConfiguredPath)
		_, secretField, _ := strings.Cut(s.Path, ".")
		_, written := sec[secretField]
		assert.False(t, written, s.Path)

		// The clear path is read from JSON.
		_, clearField, _ := strings.Cut(s.ClearPath, ".")
		var in Settings
		require.NoError(t, json.Unmarshal([]byte(`{"`+section+`":{"`+clearField+`":true}}`), &in))
		in.KeepStoredSecrets(settingsWithFakeSecrets())
		out, err := json.Marshal(in)
		require.NoError(t, err)
		assert.Contains(t, string(out), `"`+field+`":false`, "%s does not remove %s", s.ClearPath, s.Path)
	}
}
