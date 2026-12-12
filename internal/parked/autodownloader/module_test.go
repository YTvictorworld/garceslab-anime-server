package autodownloader

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"seanime/internal/shared/parking"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

// Every parked route answers 501 feature_parked; the settings route is not here.
func TestRoutesAnswerFeatureParked(t *testing.T) {
	e := echo.New()
	New().Routes(e.Group("/api/v1"))
	routes := e.Routes()
	if len(routes) != 15 {
		t.Fatalf("%d routes, want 15", len(routes))
	}
	want := `{"error":"Auto-downloader: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	for _, r := range routes {
		if strings.HasPrefix(r.Path, "/api/v1/settings") {
			t.Errorf("%s %s saves the app settings: it must stay in internal/handlers", r.Method, r.Path)
		}
		path := strings.ReplaceAll(r.Path, ":id", "21")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(r.Method, path, nil))
		if rec.Code != http.StatusNotImplemented || rec.Body.String() != want {
			t.Errorf("%s %s = %d %q, want 501 %q", r.Method, path, rec.Code, rec.Body.String(), want)
		}
	}
}

func TestAutoDownloaderIsSwitchedOff(t *testing.T) {
	a := New().AutoDownloader()
	ctx := context.Background()
	res, err := a.Simulate(ctx, 1, 2)
	for i, err := range []error{a.Run(ctx), err} {
		if !errors.Is(err, parking.ErrParked) {
			t.Errorf("call %d: %v, want ErrParked", i, err)
		}
	}
	if res != nil {
		t.Error("values from a switched-off implementation")
	}
	m := New()
	if m.Name() != "autodownloader" || !m.Parked() || m.Start(ctx) != nil || m.Stop(ctx) != nil {
		t.Error("lifecycle")
	}
}
