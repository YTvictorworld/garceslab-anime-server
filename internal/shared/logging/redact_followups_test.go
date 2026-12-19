package logging

import (
	"strings"
	"testing"
)

// #278 follow-ups from the review of #281. FAKE… values stand for real secrets.

func checkRedacted(t *testing.T, cases []struct{ in, want string }) {
	t.Helper()
	for _, tc := range cases {
		got := RedactText(tc.in)
		if got != tc.want {
			t.Errorf("RedactText(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if strings.Contains(got, "FAKE") {
			t.Errorf("RedactText(%q) leaks the secret: %q", tc.in, got)
		}
	}
}

// A credential after Bearer/Token counts from 16 characters of any kind (or 8 with a digit), and
// "token: …" is a secret header like "api_key: …".
func TestRedactTextCredentialThresholdAndTokenHeader(t *testing.T) {
	checkRedacted(t, []struct{ in, want string }{
		{`Bearer FAKEabcdefghijkl`, `Bearer <hidden>`},          // 16 letters
		{`sent Token FAKEabcdefghijklm`, `sent Token <hidden>`}, // 17 letters
		{`token: FAKEabc`, `token: <hidden>`},
		{`Token: FAKEabcdefghijkl`, `Token: <hidden>`},
	})
	for _, in := range []string{`the bearer of bad news`, `Bearer token expired`} {
		if got := RedactText(in); got != in {
			t.Errorf("RedactText(%q) = %q, want it unchanged", in, got)
		}
	}
}

// A secret name with a prefix joined by "_" or "-" (id_token, user_token, x-api-key) is still a
// secret name, outside URLs and in JSON.
func TestRedactTextPrefixedSecretNames(t *testing.T) {
	checkRedacted(t, []struct{ in, want string }{
		{`id_token=FAKE123&x=1`, `id_token=<hidden>&x=1`},
		{`failed user_token=FAKE123`, `failed user_token=<hidden>`},
		{`x-api-key=FAKE123`, `x-api-key=<hidden>`},
		{`{"id_token":"FAKE123","ok":true}`, `{"id_token":"<hidden>","ok":true}`},
		{`{"x-api-key": "FAKE123"}`, `{"x-api-key": "<hidden>"}`},
		{`id_token: FAKE123`, `id_token: <hidden>`},
	})
	for _, in := range []string{`sort key=title`, `monkey=banana`, `tokens=3`} {
		if got := RedactText(in); got != in {
			t.Errorf("RedactText(%q) = %q, want it unchanged", in, got)
		}
	}
}

// A magnet link with a pair url.ParseQuery rejects (a ";" or a stray "%") keeps the info hash
// it could read; the rejected pair counts as "something followed".
func TestRedactMagnetKeepsTheHashWhenAPairIsMalformed(t *testing.T) {
	cases := []struct{ in, want string }{
		{"magnet:?xt=urn:btih:abc123&dn=a;b&tr=https%3A%2F%2Ftracker.example%2FFAKEPASS", "magnet:?xt=urn:btih:abc123&…"},
		{"magnet:?xt=urn:btih:abc123&tr=https://tracker.example/FAKEPASS%zz", "magnet:?xt=urn:btih:abc123&…"},
		{"magnet:?xt=urn:btih:abc123;tr=FAKEPASS", "magnet:…"},
	}
	for _, tc := range cases {
		if got := RedactMagnet(tc.in); got != tc.want {
			t.Errorf("RedactMagnet(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
