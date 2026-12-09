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
