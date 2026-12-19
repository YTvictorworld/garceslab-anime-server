package models

import "github.com/goccy/go-json"

// The settings' passwords and API keys stay on the server (#288), like the debrid API key (#277):
// no client, device or plugin gets them. The JSON of the sections that hold them
// (MediaPlayerSettings, TorrentSettings, NakamaSettings) leaves them out and says, with a
// ...Configured flag, whether one is stored. A client that saves the settings sends an empty value
// to keep the stored one, a new value to replace it, or the Clear... flag to remove it
// (Settings.KeepStoredSecrets, which Database.UpsertSettings applies to every save).

// SecretSetting names one secret of the settings by its JSON paths.
type SecretSetting struct {
	// Path is the secret's path, e.g. "mediaPlayer.vlcPassword".
	Path string
	// ClearPath is the path of the flag that removes it, e.g. "mediaPlayer.clearVlcPassword".
	ClearPath string
	// ConfiguredPath is the path of the flag that tells whether one is stored.
	ConfiguredPath string
}

// SecretSettings lists every secret of the app settings (models.Settings).
var SecretSettings = []SecretSetting{
	{"mediaPlayer.vlcPassword", "mediaPlayer.clearVlcPassword", "mediaPlayer.vlcPasswordConfigured"},
	{"mediaPlayer.vcTranslateApiKey", "mediaPlayer.clearVcTranslateApiKey", "mediaPlayer.vcTranslateApiKeyConfigured"},
	{"torrent.qbittorrentPassword", "torrent.clearQbittorrentPassword", "torrent.qbittorrentPasswordConfigured"},
	{"torrent.transmissionPassword", "torrent.clearTransmissionPassword", "torrent.transmissionPasswordConfigured"},
	{"nakama.hostPassword", "nakama.clearHostPassword", "nakama.hostPasswordConfigured"},
	{"nakama.remoteServerPassword", "nakama.clearRemoteServerPassword", "nakama.remoteServerPasswordConfigured"},
}

// hideSecret empties a secret in a copy for clients and sets its flags.
func hideSecret(value *string, configured *bool, clear *bool) {
	*configured = *value != "" || *configured
	*value = ""
	*clear = false
}

// keepSecret applies the save rules to one secret: clear removes it, an empty value keeps prev, a
// new value replaces it. The configured flag a client sent back is replaced by the truth.
func keepSecret(value *string, clear *bool, configured *bool, prev string) {
	switch {
	case *clear:
		*value = ""
	case *value == "":
		*value = prev
	}
	*clear = false
	*configured = *value != ""
}

// ForClient returns a copy of the settings without their passwords and API keys, with the
// ...Configured flags set. Use it for anything that leaves the server without going through JSON;
// JSON already leaves them out (MarshalJSON of each section). The sections without secrets are
// shared with s: don't change them.
func (s *Settings) ForClient() *Settings {
	if s == nil {
		return nil
	}
	ret := *s
	ret.MediaPlayer = s.MediaPlayer.ForClient()
	ret.Torrent = s.Torrent.ForClient()
	ret.Nakama = s.Nakama.ForClient()
	return &ret
}

// KeepStoredSecrets applies the save rules of the secrets to settings about to be saved: an empty
// value keeps the stored one (prev), a new value replaces it, and a Clear... flag removes it. It
// changes s, never prev.
func (s *Settings) KeepStoredSecrets(prev *Settings) {
	if s == nil {
		return
	}
	var prevMedia *MediaPlayerSettings
	var prevTorrent *TorrentSettings
	var prevNakama *NakamaSettings
	if prev != nil {
		prevMedia, prevTorrent, prevNakama = prev.MediaPlayer, prev.Torrent, prev.Nakama
	}
	// A save without a section writes it empty: one that keeps the stored secrets is made for it.
	if s.MediaPlayer == nil && prevMedia != nil && (prevMedia.VlcPassword != "" || prevMedia.VcTranslateApiKey != "") {
		s.MediaPlayer = &MediaPlayerSettings{}
	}
	if s.Torrent == nil && prevTorrent != nil && (prevTorrent.QBittorrentPassword != "" || prevTorrent.TransmissionPassword != "") {
		s.Torrent = &TorrentSettings{}
	}
	if s.Nakama == nil && prevNakama != nil && (prevNakama.HostPassword != "" || prevNakama.RemoteServerPassword != "") {
		s.Nakama = &NakamaSettings{}
	}
	// A section that is the stored one itself (a shallow copy of the cached settings) holds the
	// stored secrets already, and is shared with every reader: it is never written to.
	if s.MediaPlayer != prevMedia {
		s.MediaPlayer.KeepStoredSecrets(prevMedia)
	}
	if s.Torrent != prevTorrent {
		s.Torrent.KeepStoredSecrets(prevTorrent)
	}
	if s.Nakama != prevNakama {
		s.Nakama.KeepStoredSecrets(prevNakama)
	}
}

// ForClient returns a copy without the VLC password and the translation API key.
func (s *MediaPlayerSettings) ForClient() *MediaPlayerSettings {
	if s == nil {
		return nil
	}
	ret := *s
	hideSecret(&ret.VlcPassword, &ret.VlcPasswordConfigured, &ret.ClearVlcPassword)
	hideSecret(&ret.VcTranslateApiKey, &ret.VcTranslateApiKeyConfigured, &ret.ClearVcTranslateApiKey)
	return &ret
}

// MarshalJSON writes the settings without the VLC password and the translation API key.
func (s MediaPlayerSettings) MarshalJSON() ([]byte, error) {
	type plain MediaPlayerSettings // same fields, without this method
	return json.Marshal(plain(*s.ForClient()))
}

// KeepStoredSecrets: see Settings.KeepStoredSecrets.
func (s *MediaPlayerSettings) KeepStoredSecrets(prev *MediaPlayerSettings) {
	if s == nil {
		return
	}
	var p MediaPlayerSettings
	if prev != nil {
		p = *prev
	}
	keepSecret(&s.VlcPassword, &s.ClearVlcPassword, &s.VlcPasswordConfigured, p.VlcPassword)
	keepSecret(&s.VcTranslateApiKey, &s.ClearVcTranslateApiKey, &s.VcTranslateApiKeyConfigured, p.VcTranslateApiKey)
}

// ForClient returns a copy without the qBittorrent and Transmission passwords.
func (s *TorrentSettings) ForClient() *TorrentSettings {
	if s == nil {
		return nil
	}
	ret := *s
	hideSecret(&ret.QBittorrentPassword, &ret.QBittorrentPasswordConfigured, &ret.ClearQBittorrentPassword)
	hideSecret(&ret.TransmissionPassword, &ret.TransmissionPasswordConfigured, &ret.ClearTransmissionPassword)
	return &ret
}

// MarshalJSON writes the settings without the qBittorrent and Transmission passwords.
func (s TorrentSettings) MarshalJSON() ([]byte, error) {
	type plain TorrentSettings // same fields, without this method
	return json.Marshal(plain(*s.ForClient()))
}

// KeepStoredSecrets: see Settings.KeepStoredSecrets.
func (s *TorrentSettings) KeepStoredSecrets(prev *TorrentSettings) {
	if s == nil {
		return
	}
	var p TorrentSettings
	if prev != nil {
		p = *prev
	}
	keepSecret(&s.QBittorrentPassword, &s.ClearQBittorrentPassword, &s.QBittorrentPasswordConfigured, p.QBittorrentPassword)
	keepSecret(&s.TransmissionPassword, &s.ClearTransmissionPassword, &s.TransmissionPasswordConfigured, p.TransmissionPassword)
}

// ForClient returns a copy without the Nakama host and remote server passwords.
func (s *NakamaSettings) ForClient() *NakamaSettings {
	if s == nil {
		return nil
	}
	ret := *s
	hideSecret(&ret.HostPassword, &ret.HostPasswordConfigured, &ret.ClearHostPassword)
	hideSecret(&ret.RemoteServerPassword, &ret.RemoteServerPasswordConfigured, &ret.ClearRemoteServerPassword)
	return &ret
}

// MarshalJSON writes the settings without the Nakama passwords.
func (s NakamaSettings) MarshalJSON() ([]byte, error) {
	type plain NakamaSettings // same fields, without this method
	return json.Marshal(plain(*s.ForClient()))
}

// KeepStoredSecrets: see Settings.KeepStoredSecrets.
func (s *NakamaSettings) KeepStoredSecrets(prev *NakamaSettings) {
	if s == nil {
		return
	}
	var p NakamaSettings
	if prev != nil {
		p = *prev
	}
	keepSecret(&s.HostPassword, &s.ClearHostPassword, &s.HostPasswordConfigured, p.HostPassword)
	keepSecret(&s.RemoteServerPassword, &s.ClearRemoteServerPassword, &s.RemoteServerPasswordConfigured, p.RemoteServerPassword)
}
