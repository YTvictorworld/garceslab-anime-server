package logging

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// secret stands for a debrid API key; it must never reach the text.
const secret = "SECRET123"

func TestRedactText(t *testing.T) {
	cases := []struct{ in, want string }{
		{`Get "https://api.torbox.app/v1/api/torrents/requestdl?token=SECRET123&torrent_id=1": EOF`,
			`Get "https://api.torbox.app/…": EOF`},
		{`parse "https://store.example/dl?token=SECRET123&filename=a b.mkv": invalid character " " in host name`,
			`parse "https://store.example/…": invalid character " " in host name`},
		{`see https://user:SECRET123@host.example/path?x=1 now`, `see https://host.example/… now`},
		{`request failed: token=SECRET123&id=4`, `request failed: token=<hidden>&id=4`},
		{`apikey=SECRET123`, `apikey=<hidden>`},
		{`Authorization: Bearer SECRET123`, `Authorization: Bearer <hidden>`},
		{`no link here`, `no link here`},
		{`https://cdn.example`, `https://cdn.example`},
	}
	for _, tc := range cases {
		got := RedactText(tc.in)
		if got != tc.want {
			t.Errorf("RedactText(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if strings.Contains(got, secret) {
			t.Errorf("RedactText(%q) leaks the secret: %q", tc.in, got)
		}
	}
}

// failingServer answers by closing the connection, so a request fails with Go's own error, which
// quotes the whole request URL.
func failingServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			// The redirect target holds the token and points to a closed port.
			http.Redirect(w, r, "http://127.0.0.1:1/dl?token="+secret, http.StatusFound)
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRedactErrorDropsTheURLOfHTTPAndParseErrors(t *testing.T) {
	srv := failingServer(t)
	client := &http.Client{Timeout: 5 * time.Second}

	_, closeErr := client.Get(srv.URL + "/torrents/requestdl?token=" + secret + "&torrent_id=1")
	_, redirectErr := client.Get(srv.URL + "/redirect")
	_, parseErr := url.Parse("https://store example/dl?token=" + secret)
	for name, raw := range map[string]error{"closed connection": closeErr, "redirect": redirectErr, "url.Parse": parseErr} {
		t.Run(name, func(t *testing.T) {
			if raw == nil || !strings.Contains(raw.Error(), secret) {
				t.Fatalf("the setup should produce an error with the token, got %v", raw)
			}
			wrapped := fmt.Errorf("torbox: Failed to get download URL: %w", raw)
			got := RedactError(wrapped)
			if strings.Contains(got.Error(), secret) || strings.Contains(got.Error(), "?") {
				t.Fatalf("RedactError leaks the link: %q", got.Error())
			}
			if !strings.HasPrefix(got.Error(), "torbox: Failed to get download URL: ") {
				t.Errorf("the plain reason before the URL is kept, got %q", got.Error())
			}
			var ue *url.Error
			if errors.As(got, &ue) {
				t.Errorf("the *url.Error (which holds the URL) is still reachable: %v", ue)
			}
		})
	}
}

func TestRedactErrorKeepsTheErrorChain(t *testing.T) {
	if RedactError(nil) != nil {
		t.Fatal("nil stays nil")
	}
	plain := errors.New("torrent is dead")
	if RedactError(plain) != plain {
		t.Error("an error with nothing to hide is returned as it is")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:1/x?token="+secret, nil)
	_, err := http.DefaultClient.Do(req)
	got := RedactError(fmt.Errorf("wrapped: %w", err))
	if !errors.Is(got, context.Canceled) {
		t.Errorf("errors.Is(context.Canceled) is lost: %v", got)
	}
	if strings.Contains(got.Error(), secret) {
		t.Errorf("leak: %q", got.Error())
	}

	sentinel := errors.New("rate limited")
	withToken := fmt.Errorf("GET https://api.example/x?token=%s: %w", secret, sentinel)
	got = RedactError(withToken)
	if !errors.Is(got, sentinel) {
		t.Errorf("errors.Is(sentinel) is lost: %v", got)
	}
	if RedactError(got) != got {
		t.Error("redacting twice changes nothing")
	}
}
