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
