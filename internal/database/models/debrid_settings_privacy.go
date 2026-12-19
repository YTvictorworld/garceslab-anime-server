package models

import "github.com/goccy/go-json"

// The debrid API key is handled on the server only (#277): no client, device or plugin gets it.

// ForClient returns a copy of the settings without the API key, with ApiKeyConfigured telling
// whether one is stored. Use it for anything that leaves the server without going through JSON
// (for example a plugin's JavaScript value); JSON already goes through MarshalJSON.
func (s *DebridSettings) ForClient() *DebridSettings {
	if s == nil {
		return nil
	}
	ret := *s
	ret.ApiKeyConfigured = s.ApiKey != "" || s.ApiKeyConfigured
	ret.ApiKey = ""
	ret.ClearApiKey = false
	return &ret
}

// MarshalJSON writes the settings without the API key, so no response, event or log line can
// carry it, whatever path it takes.
func (s DebridSettings) MarshalJSON() ([]byte, error) {
	type plain DebridSettings // same fields, without this method
	return json.Marshal(plain(*s.ForClient()))
}

// KeepStoredApiKey applies the save rules of the API key to settings a client sent: an empty key
// keeps the stored one (prev), a non-empty key replaces it, and ClearApiKey removes it. It changes
// s, never prev.
func (s *DebridSettings) KeepStoredApiKey(prev *DebridSettings) {
	if s == nil {
		return
	}
	switch {
	case s.ClearApiKey:
		s.ApiKey = ""
	case s.ApiKey == "" && prev != nil:
		s.ApiKey = prev.ApiKey
	}
	s.ClearApiKey = false
	s.ApiKeyConfigured = s.ApiKey != ""
}
