package logging

import (
	"errors"
	"fmt"
	"testing"
)

type codedTestError struct{ error }

func (codedTestError) ErrorCode() string { return "SEARCH_RATE_LIMITED" }

// Garceslab Anime (#363): an extension's raw error never reaches a client; the cause stays in
// the chain; a coded error keeps its own text; other errors are only redacted.
func TestClientError(t *testing.T) {
	for _, raw := range []error{
		errors.New("promise rejected: map[code:BOOM name:APIError status:500]"),
		fmt.Errorf("debrid: %w", errors.New("method getTorrentMagnetLink execution failed: TypeError: x is undefined")),
	} {
		got := ClientError(raw)
		if got.Error() != ExtensionFailedText || !errors.Is(got, raw) {
			t.Fatalf("%v: got %q", raw, got)
		}
	}
	coded := fmt.Errorf("x: %w", codedTestError{errors.New("promise rejected: map[status:429]")})
	if ClientError(coded) != coded {
		t.Fatal("a coded error must keep its text")
	}
	plain := errors.New("no torrents found")
	if ClientError(plain).Error() != "no torrents found" {
		t.Fatal("a plain error is unchanged")
	}
	if ClientError(nil) != nil {
		t.Fatal("nil stays nil")
	}
}
