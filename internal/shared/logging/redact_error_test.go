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
			// The chain is kept (#278), but the *url.Error errors.As finds is a redacted copy.
			var ue *url.Error
			if !errors.As(got, &ue) {
				t.Fatalf("errors.As(*url.Error) is lost: %v", got)
			}
			if strings.Contains(ue.URL, secret) || strings.Contains(ue.Error(), secret) {
				t.Errorf("the *url.Error reached through errors.As holds the URL: %q", ue.Error())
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

// errLinkExpired is a sentinel a caller wraps around the HTTP client's error.
var errLinkExpired = errors.New("link expired")

// #278: RedactError changes only the text. A sentinel wrapped between the outer error and the
// *url.Error (fmt.Errorf("%w: %w", ErrX, urlErr)) is still found, and so is the *url.Error's own
// cause; a *url.Error reached through errors.As shows no link either.
func TestRedactErrorKeepsSentinelsAroundTheURLError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:1/dl?token="+secret, nil)
	_, urlErr := http.DefaultClient.Do(req)
	if urlErr == nil || !strings.Contains(urlErr.Error(), secret) {
		t.Fatalf("the setup should produce a *url.Error with the token, got %v", urlErr)
	}

	for name, raw := range map[string]error{
		"two %w":         fmt.Errorf("%w: %w", errLinkExpired, urlErr),
		"nested":         fmt.Errorf("stream: %w", fmt.Errorf("%w: %w", errLinkExpired, urlErr)),
		"errors.Join":    errors.Join(errLinkExpired, urlErr),
		"sentinel first": fmt.Errorf("torbox: %w (%w)", errLinkExpired, urlErr),
	} {
		t.Run(name, func(t *testing.T) {
			got := RedactError(raw)
			if strings.Contains(got.Error(), secret) {
				t.Fatalf("leak: %q", got.Error())
			}
			if !errors.Is(got, errLinkExpired) {
				t.Errorf("errors.Is(errLinkExpired) is lost: %v", got)
			}
			if !errors.Is(got, context.Canceled) {
				t.Errorf("errors.Is(context.Canceled) is lost: %v", got)
			}
			var ue *url.Error
			if errors.As(got, &ue) && (strings.Contains(ue.URL, secret) || strings.Contains(ue.Error(), secret)) {
				t.Errorf("the *url.Error reached through errors.As shows the link: %q", ue.Error())
			}
			var timeout interface{ Timeout() bool }
			if errors.As(got, &timeout) {
				if e, ok := timeout.(error); ok && strings.Contains(e.Error(), secret) {
					t.Errorf("an interface target reaches the link: %q", e.Error())
				}
			}
		})
	}
}

// #278: secrets RedactText used to miss, and plain text it used to mangle.
func TestRedactTextCoversMoreSecretShapesAndLeavesPlainTextAlone(t *testing.T) {
	hidden := []struct{ in, want string }{
		// URL-encoded parameters outside a URL.
		{`next=%2Fdl%3Ftoken%3DSECRET123%26id%3D1`, `next=%2Fdl%3Ftoken%3D<hidden>%26id%3D1`},
		{`state token%3DSECRET123 rejected`, `state token%3D<hidden> rejected`},
		// JSON bodies.
		{`body: {"token":"SECRET123","id":1}`, `body: {"token":"<hidden>","id":1}`},
		{`{"api_key": "SECRET123"}`, `{"api_key": "<hidden>"}`},
		{`{"access_token":"SECRET\"123"}`, `{"access_token":"<hidden>"}`},
		// Header-style secrets.
		{`X-Api-Key: SECRET123`, `X-Api-Key: <hidden>`},
		{`api_key: SECRET123`, `api_key: <hidden>`},
		{`Authorization: Basic U0VDUkVUMTIzOnB3`, `Authorization: Basic <hidden>`},
		{`Authorization: Token SECRET123`, `Authorization: Token <hidden>`},
		{`authorization:SECRET123`, `authorization: <hidden>`},
		{`sent Token SECRET123abc to the API`, `sent Token <hidden> to the API`},
		{`Bearer SECRET123`, `Bearer <hidden>`},
		// JSON-escaped URLs.
		{`{"link":"https:\/\/store.example\/dl?token=SECRET123"}`, `{"link":"https:\/\/store.example\/…"}`},
	}
	for _, tc := range hidden {
		got := RedactText(tc.in)
		if got != tc.want {
			t.Errorf("RedactText(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if strings.Contains(got, "SECRET") || strings.Contains(got, "U0VDUkVU") {
			t.Errorf("RedactText(%q) leaks the secret: %q", tc.in, got)
		}
	}

	unchanged := []string{
		`the bearer of bad news`,
		`Bearer token expired`,
		`sort key=title`,
		`token expired, try again`,
		`token refresh-required`,
		`passkey required`,
	}
	for _, in := range unchanged {
		if got := RedactText(in); got != in {
			t.Errorf("RedactText(%q) = %q, want it unchanged", in, got)
		}
	}

	kept := []struct{ in, want string }{
		{`(see https://store.example/dl?token=SECRET123)`, `(see https://store.example/…)`},
		{`[https://store.example/dl?token=SECRET123]`, `[https://store.example/…]`},
		{`failed (token=SECRET123)`, `failed (token=<hidden>)`},
		{`links: https://a.example/x?token=SECRET123, https://b.example.`, `links: https://a.example/…, https://b.example.`},
	}
	for _, tc := range kept {
		if got := RedactText(tc.in); got != tc.want {
			t.Errorf("RedactText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
