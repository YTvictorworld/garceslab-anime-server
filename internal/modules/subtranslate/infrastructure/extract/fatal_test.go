package extract

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"seanime/internal/modules/subtranslate/domain"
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
	for _, err := range []error{errors.New("extract: open link: refused"), errors.New("unexpected EOF")} {
		if !fatalRead(ctx, err) {
			t.Errorf("%v (the link or the network) must stop the reading", err)
		}
	}
	for _, err := range []error{ErrCorrupt, fmt.Errorf("%w: odd", ErrUnsupportedEncoding)} {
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

// Review: a link that can't be refreshed in the middle of a reading must not end it "complete"
// with lines missing: the reading fails, and the job tries again later.
func TestLinkFailureMidReadIsNotComplete(t *testing.T) {
	e := newEnv(t, mkvOpts{clusters: 8}, Options{})
	h := e.header(t)
	e.srv.setHook(func(n int, w http.ResponseWriter, r *http.Request) bool {
		if n >= 2 {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		return false
	})
	refused := &failingLinks{links: e.links, after: 2}
	var got int
	err := e.x.Extract(context.Background(), refused.link, h, tASS, -1, func(b []domain.Line) error {
		got += len(b)
		return nil
	})
	if err == nil {
		t.Fatalf("a link that can't be refreshed must fail the reading (got %d of %d lines)", got, len(e.file.ass))
	}
}

// failingLinks opens links normally, then fails every open after the first ones.
type failingLinks struct {
	links *links
	after int
	n     int
}

func (f *failingLinks) link(ctx context.Context) (string, func(), error) {
	f.n++
	if f.n > f.after {
		return "", nil, errors.New("temporary failure opening the link")
	}
	return f.links.link(ctx)
}
