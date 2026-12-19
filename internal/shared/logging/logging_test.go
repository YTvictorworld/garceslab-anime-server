package logging

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

func TestForModule(t *testing.T) {
	var buf bytes.Buffer
	logger := ForModule(zerolog.New(&buf), "episodetags")
	logger.Info().Msg("hello")
	if got := buf.String(); !strings.Contains(got, `"module":"episodetags"`) || !strings.Contains(got, `"message":"hello"`) {
		t.Fatalf("got %s", got)
	}
}

func TestRedactURL(t *testing.T) {
	// Made-up secrets: none of them may survive.
	const secret = "s3cr3t-T0KEN"
	cases := []struct{ in, want string }{
		{"", ""},
		{"https://api.example.com", "https://api.example.com"},
		{"https://api.example.com/", "https://api.example.com"},
		{"https://api.example.com/v1/torrents?apikey=" + secret, "https://api.example.com/…"},
		{"https://user:" + secret + "@dl.example.com/file.mkv", "https://dl.example.com/…"},
		{"https://cdn.example.com/dl/" + secret + "/episode.mkv", "https://cdn.example.com/…"},
		{"https://aio.example.com/eyJ" + secret + "fQ==/manifest.json", "https://aio.example.com/…"},
		{"https://example.com/#token=" + secret, "https://example.com/…"},
		{"https://example.com?", "https://example.com/…"},
		{"HTTP://Example.com:8080/x", "http://Example.com:8080/…"},
		{"magnet:?xt=urn:btih:abc&tr=https://tracker.example/" + secret + "/announce", "magnet:…"},
		{"mailto:", "mailto:"},
		{"not a url " + secret, Hidden},
		{"/relative/" + secret, Hidden},
		{"://broken", Hidden},
	}
	for _, tc := range cases {
		got := RedactURL(tc.in)
		if got != tc.want {
			t.Errorf("RedactURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if strings.Contains(got, secret) {
			t.Errorf("RedactURL(%q) leaks the secret: %q", tc.in, got)
		}
	}
}

// #278: a magnet link's trackers can carry a private tracker's passkey; only the info hash is
// logged, alone or inside a text.
func TestRedactMagnetKeepsOnlyTheInfoHash(t *testing.T) {
	const passkey = "FAKEPASSKEY278"
	magnet := "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Show+-+09" +
		"&tr=https%3A%2F%2Ftracker.example%2F" + passkey + "%2Fannounce&tr=udp://open.example:1337/announce?passkey=" + passkey
	cases := []struct{ in, want string }{
		{magnet, "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&…"},
		{"magnet:?xt=urn:btih:abc", "magnet:?xt=urn:btih:abc"},
		{"magnet:?tr=https%3A%2F%2Ftracker.example%2F" + passkey, "magnet:…"},
		{"magnet:?xt=urn:btih:abc%zz&tr=" + passkey, "magnet:…"},
		{"https://tracker.example/" + passkey + "/dl.torrent", "https://tracker.example/…"},
	}
	for _, tc := range cases {
		if got := RedactMagnet(tc.in); got != tc.want {
			t.Errorf("RedactMagnet(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	text := "could not add " + magnet + ", try again"
	got := RedactText(text)
	if strings.Contains(got, passkey) {
		t.Fatalf("RedactText leaks the passkey: %q", got)
	}
	if want := "could not add magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&…, try again"; got != want {
		t.Errorf("RedactText(%q) = %q, want %q", text, got, want)
	}
}
