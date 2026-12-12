package torrentclients

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"seanime/internal/shared/parking"
	"testing"

	"github.com/labstack/echo/v4"
)

// Every parked route answers 501 feature_parked.
func TestRoutesAnswerFeatureParked(t *testing.T) {
	e := echo.New()
	New().Routes(e.Group("/api/v1"))
	routes := e.Routes()
	if len(routes) != 6 {
		t.Fatalf("%d routes, want 6", len(routes))
	}
	want := `{"error":"Torrent clients: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	for _, r := range routes {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(r.Method, r.Path, nil))
		if rec.Code != http.StatusNotImplemented || rec.Body.String() != want {
			t.Errorf("%s %s = %d %q, want 501 %q", r.Method, r.Path, rec.Code, rec.Body.String(), want)
		}
	}
}

func TestTorrentClientsAreSwitchedOff(t *testing.T) {
	c := New().TorrentClients()
	ctx := context.Background()
	list, err1 := c.ActiveTorrents(ctx, nil, "")
	files, err2 := c.Files(ctx, "hash")
	for i, err := range []error{err1, err2, c.AddMagnets(ctx, []string{"magnet:?xt=urn:btih:x"}, "/tmp")} {
		if !errors.Is(err, parking.ErrParked) {
			t.Errorf("call %d: %v, want ErrParked", i, err)
		}
	}
	if list != nil || files != nil {
		t.Error("values from a switched-off implementation")
	}
	m := New()
	if m.Name() != "torrentclients" || !m.Parked() || m.Start(ctx) != nil || m.Stop(ctx) != nil {
		t.Error("lifecycle")
	}
}
