package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Review of #288: a client that can't see a password could still change where it is sent (the
// qBittorrent or Transmission host, the player host, the Nakama server URL, the translation
// provider or its endpoint) and the kept password would then go to that new address. A save that
// changes a secret's destination without sending the secret again now removes it.
func TestKeepStoredSecretsDropsASecretWhoseDestinationChanged(t *testing.T) {
	prev := settingsWithFakeSecrets()
	prev.MediaPlayer.Host = "127.0.0.1"
	prev.Torrent.QBittorrentHost = "192.0.2.10"
	prev.Torrent.TransmissionHost = "192.0.2.11"
	prev.MediaPlayer.VcTranslateProvider = "openai-compatible"
	prev.MediaPlayer.VcTranslateBaseUrl = "http://192.0.2.20/v1"

	// A client's save (no secrets) that moves every destination.
	next := &Settings{
		MediaPlayer: &MediaPlayerSettings{Host: "198.51.100.1", VcTranslateProvider: "openai-compatible", VcTranslateBaseUrl: "http://198.51.100.2/v1"},
		Torrent:     &TorrentSettings{QBittorrentHost: "198.51.100.3", TransmissionHost: "198.51.100.4"},
		Nakama:      &NakamaSettings{RemoteServerURL: "http://198.51.100.5"},
	}
	next.KeepStoredSecrets(prev)
	assert.Empty(t, next.MediaPlayer.VlcPassword, "the VLC password follows a new player host")
	assert.Empty(t, next.MediaPlayer.VcTranslateApiKey, "the translation key follows a new endpoint")
	assert.Empty(t, next.Torrent.QBittorrentPassword, "the qBittorrent password follows a new host")
	assert.Empty(t, next.Torrent.TransmissionPassword, "the Transmission password follows a new host")
	assert.Empty(t, next.Nakama.RemoteServerPassword, "the Nakama passcode follows a new server URL")
	assert.Equal(t, fakeNakamaHostPassword, next.Nakama.HostPassword, "the host passcode isn't sent anywhere")
	assert.False(t, next.Torrent.QBittorrentPasswordConfigured)

	// The same destinations (as the server cleans them: quotes and spaces) keep them.
	same := &Settings{
		MediaPlayer: &MediaPlayerSettings{Host: " 127.0.0.1 ", VcTranslateProvider: "OpenAI-Compatible", VcTranslateBaseUrl: "http://192.0.2.20/v1 "},
		Torrent:     &TorrentSettings{QBittorrentHost: `"192.0.2.10"`, TransmissionHost: "192.0.2.11"},
		Nakama:      &NakamaSettings{RemoteServerURL: "http://192.0.2.1"},
	}
	same.KeepStoredSecrets(prev)
	assert.Equal(t, fakeVlcPassword, same.MediaPlayer.VlcPassword)
	assert.Equal(t, fakeTranslateApiKey, same.MediaPlayer.VcTranslateApiKey)
	assert.Equal(t, fakeQBittorrentPassword, same.Torrent.QBittorrentPassword)
	assert.Equal(t, fakeTransmissionPassword, same.Torrent.TransmissionPassword)
	assert.Equal(t, fakeNakamaRemotePassword, same.Nakama.RemoteServerPassword)

	// A new destination with the secret typed again keeps the new one.
	moved := &Settings{Torrent: &TorrentSettings{QBittorrentHost: "198.51.100.3", QBittorrentPassword: "typed-again"}}
	moved.KeepStoredSecrets(prev)
	assert.Equal(t, "typed-again", moved.Torrent.QBittorrentPassword)

	// Another translation provider: the key was for the old one.
	other := &Settings{MediaPlayer: &MediaPlayerSettings{Host: "127.0.0.1", VcTranslateProvider: "openai"}}
	other.KeepStoredSecrets(prev)
	assert.Empty(t, other.MediaPlayer.VcTranslateApiKey)

	// The endpoint only matters for the openai-compatible provider.
	prevOpenAI := settingsWithFakeSecrets() // provider "openai"
	ignored := &Settings{MediaPlayer: &MediaPlayerSettings{VcTranslateProvider: "openai", VcTranslateBaseUrl: "http://198.51.100.2/v1"}}
	ignored.KeepStoredSecrets(prevOpenAI)
	assert.Equal(t, fakeTranslateApiKey, ignored.MediaPlayer.VcTranslateApiKey)

	// A save without a section keeps its secrets and where they go.
	missing := &Settings{}
	missing.KeepStoredSecrets(prev)
	assert.Equal(t, fakeQBittorrentPassword, missing.Torrent.QBittorrentPassword)
	assert.Equal(t, "192.0.2.10", missing.Torrent.QBittorrentHost)
	assert.Equal(t, fakeNakamaRemotePassword, missing.Nakama.RemoteServerPassword)
	assert.Equal(t, "http://192.0.2.1", missing.Nakama.RemoteServerURL)
}
