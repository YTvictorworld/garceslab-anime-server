package extract

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// Only errors that stop fetching the file stop the reading; one bad block loses one line.
func TestFatalRead(t *testing.T) {
	ctx := context.Background()
	for _, err := range []error{ErrLinkRejected, fmt.Errorf("x: %w", ErrNoRange), fmt.Errorf("%w: 404", ErrHTTPStatus), context.Canceled,
		fmt.Errorf("flush: %w", emitError{errors.New("the caller stopped")})} {
		if !fatalRead(ctx, err) {
			t.Errorf("%v must stop the reading", err)
		}
	}
	for _, err := range []error{ErrCorrupt, fmt.Errorf("%w: odd", ErrUnsupportedEncoding), errors.New("unexpected element")} {
		if fatalRead(ctx, err) {
			t.Errorf("%v must only skip that block", err)
		}
	}
	done, cancel := context.WithCancel(ctx)
	cancel()
	if !fatalRead(done, errors.New("anything")) {
		t.Error("a cancelled reading stops")
	}
}
