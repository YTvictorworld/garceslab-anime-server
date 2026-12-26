package playtoken

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const prefix = "/api/v1/playback/hls/sess-1/"

func TestTokenIsBoundToSessionClientAndPrefix(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s, err := NewWithClock(func() time.Time { return now })
	require.NoError(t, err)
	tok := s.Sign("sess-1", "client-a", prefix, time.Hour)
	require.NotContains(t, tok, "/")
	require.NotContains(t, tok, "+")

	require.NoError(t, s.Verify(tok, "sess-1", "client-a", prefix, prefix+"master.m3u8"))
	require.NoError(t, s.Verify(tok, "sess-1", "client-a", prefix, prefix+"video/original/segment-12.ts"))

	for name, check := range map[string]func() error{
		"another viewer": func() error { return s.Verify(tok, "sess-1", "client-b", prefix, prefix+"master.m3u8") },
		"another session": func() error {
			return s.Verify(tok, "sess-2", "client-a", "/api/v1/playback/hls/sess-2/", "/api/v1/playback/hls/sess-2/master.m3u8")
		},
		"another prefix": func() error { return s.Verify(tok, "sess-1", "client-a", "/api/v1/other/", "/api/v1/other/x") },
		"a path outside": func() error {
			return s.Verify(tok, "sess-1", "client-a", prefix, "/api/v1/playback/hls/sess-2/master.m3u8")
		},
		"a path that climbs out":  func() error { return s.Verify(tok, "sess-1", "client-a", prefix, prefix+"../sess-2/master.m3u8") },
		"no client":               func() error { return s.Verify(tok, "sess-1", "", prefix, prefix+"master.m3u8") },
		"tampered expiry":         func() error { return s.Verify(tamper(tok, 1), "sess-1", "client-a", prefix, prefix+"x") },
		"tampered signature":      func() error { return s.Verify(tamper(tok, 2), "sess-1", "client-a", prefix, prefix+"x") },
		"empty":                   func() error { return s.Verify("", "sess-1", "client-a", prefix, prefix+"x") },
		"not a token":             func() error { return s.Verify("v1.x", "sess-1", "client-a", prefix, prefix+"x") },
		"the server's old scheme": func() error { return s.Verify("abc123", "sess-1", "client-a", prefix, prefix+"x") },
	} {
		require.ErrorIs(t, check(), ErrBadToken, name)
	}
}

func tamper(tok string, part int) string {
	parts := strings.Split(tok, ".")
	b := []byte(parts[part])
	if b[0] == 'A' {
		b[0] = 'B'
	} else {
		b[0] = 'A'
	}
	parts[part] = string(b)
	return strings.Join(parts, ".")
}

// A token expires with its session's lifetime, never later than 12 h after it was signed.
func TestTokenExpires(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s, err := NewWithClock(func() time.Time { return now })
	require.NoError(t, err)
	short := s.Sign("sess-1", "client-a", prefix, time.Minute)
	long := s.Sign("sess-1", "client-a", prefix, 48*time.Hour)
	unbounded := s.Sign("sess-1", "client-a", prefix, 0)

	now = now.Add(59 * time.Second)
	require.NoError(t, s.Verify(short, "sess-1", "client-a", prefix, prefix+"x"))
	now = now.Add(time.Second)
	require.ErrorIs(t, s.Verify(short, "sess-1", "client-a", prefix, prefix+"x"), ErrBadToken)

	now = time.Unix(1_800_000_000, 0).Add(MaxLifetime - time.Second)
	require.NoError(t, s.Verify(long, "sess-1", "client-a", prefix, prefix+"x"))
	require.NoError(t, s.Verify(unbounded, "sess-1", "client-a", prefix, prefix+"x"))
	now = now.Add(time.Second)
	require.ErrorIs(t, s.Verify(long, "sess-1", "client-a", prefix, prefix+"x"), ErrBadToken, "48 h is capped at 12 h")
	require.ErrorIs(t, s.Verify(unbounded, "sess-1", "client-a", prefix, prefix+"x"), ErrBadToken)
}

// Without a server password the tokens are still signed with a random secret, not a constant:
// two server starts give different tokens and refuse each other's.
func TestEachStartHasItsOwnSecret(t *testing.T) {
	now := func() time.Time { return time.Unix(1_800_000_000, 0) }
	a, err := NewWithClock(now)
	require.NoError(t, err)
	b, err := NewWithClock(now)
	require.NoError(t, err)
	ta := a.Sign("sess-1", "client-a", prefix, time.Hour)
	tb := b.Sign("sess-1", "client-a", prefix, time.Hour)
	require.NotEqual(t, ta, tb)
	require.ErrorIs(t, b.Verify(ta, "sess-1", "client-a", prefix, prefix+"x"), ErrBadToken)
	require.NotContains(t, string(a.secret), "seanime-default-secret")
}
