package source

import (
	"errors"
	"fmt"
	"testing"

	"seanime/internal/modules/subtranslate/application"
	"seanime/internal/modules/subtranslate/infrastructure/extract"
)

// Re-review: a format problem before any line (or an unknown encoding) is a file that can't be
// read, not a passing problem to retry for ever; after lines were read it is a format problem
// at one place.
func TestLineError(t *testing.T) {
	cases := []struct {
		err     error
		emitted int
		want    error
	}{
		{fmt.Errorf("%w: no cluster found", extract.ErrCorrupt), 0, application.ErrUnreadable},
		{fmt.Errorf("%w: encrypted", extract.ErrUnsupportedEncoding), 0, application.ErrUnreadable},
		{fmt.Errorf("%w: encrypted", extract.ErrUnsupportedEncoding), 12, application.ErrUnreadable},
		{fmt.Errorf("%w: a bad element", extract.ErrCorrupt), 12, application.ErrSourceFormat},
	}
	for _, c := range cases {
		if got := lineError(c.err, c.emitted); !errors.Is(got, c.want) {
			t.Errorf("%v with %d lines: %v, want %v", c.err, c.emitted, got, c.want)
		}
	}
	if lineError(nil, 3) != nil {
		t.Error("no error stays none")
	}
	if got := lineError(errors.New("network"), 0); errors.Is(got, application.ErrUnreadable) || errors.Is(got, application.ErrSourceFormat) {
		t.Errorf("a network error is retried: %v", got)
	}
}
