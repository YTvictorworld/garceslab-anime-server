package logging

import (
	"errors"
	"fmt"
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

// RedactText works on the first 8 KB only (it costs about a microsecond per
// byte) and marks the cut; a secret cut in two by it never shows a piece.
func TestRedactTextTruncatesLongTextWithoutLeakingACutSecret(t *testing.T) {
	limit := 8 << 10 // maxRedactedText
	fill := func(unit string, n int) string { return strings.Repeat(unit, n/len(unit)+1)[:n] }
	cases := map[string]string{
		"a long body":             fill("lorem ipsum ", 100*limit) + " token=FAKESECRET",
		"a JSON value at the cut": fill("a", limit-12) + `"token":"FAKESECRETVALUEFAKESECRETVALUE"}`,
		"a bearer at the cut":     fill("ab ", limit-10) + "Bearer FAKEabcdefghijklmnopqrstuvwxyz rest",
		"a quoted URL at the cut": fill("b", limit-30) + `Get "https://dl.example/x?token=FAKESECRETVALUE": EOF`,
		"a parameter at the cut":  fill("c", limit-8) + "&token=FAKESECRETVALUE&x=1",
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			got := RedactText(in)
			if len(got) > limit+64 {
				t.Fatalf("the text is not truncated: %d bytes", len(got))
			}
			if !strings.Contains(got, "[truncated") {
				t.Errorf("the cut is not marked: %q", got[max(0, len(got)-80):])
			}
			if strings.Contains(got, "FAKE") {
				t.Errorf("a piece of the secret shows: %q", got[max(0, len(got)-80):])
			}
		})
	}
	short := "nothing to cut"
	if got := RedactText(short); got != short {
		t.Errorf("a short text changes: %q", got)
	}
}

// BenchmarkRedactTextLargeBody measures a 1 MB answer body (statusError in TorBox's cached
// link step reads the whole body).
func BenchmarkRedactTextLargeBody(b *testing.B) {
	body := strings.Repeat(`{"detail":"request failed","url":"https://api.example/x?token=FAKE123"} `, 1<<20/72)
	b.SetBytes(int64(len(body)))
	b.ResetTimer()
	for b.Loop() {
		_ = RedactText(body)
	}
}

// linkError is an error type of a caller's own that holds a link.
type linkError struct{ link string }

func (e *linkError) Error() string { return "fetch " + e.link + " failed" }
func (e *linkError) Timeout() bool { return true }

// The errors.As caveat documented on RedactError: a non-*url.Error is handed over as it is to a
// target of its own type or of an interface the redacted wrapper doesn't satisfy; an `error`
// target gets the redacted text.
func TestRedactErrorAsCaveatForOtherErrorTypes(t *testing.T) {
	got := RedactError(fmt.Errorf("wrapped: %w", &linkError{link: "https://dl.example/x?token=FAKE123"}))
	if strings.Contains(got.Error(), "FAKE") {
		t.Fatalf("the text leaks: %q", got.Error())
	}

	var concrete *linkError
	if !errors.As(got, &concrete) || !strings.Contains(concrete.link, "FAKE") {
		t.Errorf("a concrete target gets the original error (documented caveat), got %v", concrete)
	}
	var timeout interface{ Timeout() bool }
	if !errors.As(got, &timeout) {
		t.Errorf("an interface target still finds the error")
	}
	var plain interface{ Error() string } // an `error` target, as vet allows it
	if errors.As(got, &plain) && strings.Contains(plain.Error(), "FAKE") {
		t.Errorf("an error target gets the redacted text, got %q", plain.Error())
	}
}
