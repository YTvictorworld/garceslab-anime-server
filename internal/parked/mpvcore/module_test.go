package mpvcore

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"seanime/internal/shared/parking"
	"testing"

	"github.com/labstack/echo/v4"
)

// The old route is still there and answers 501 feature_parked; nothing else is mounted.
func TestRouteAnswersFeatureParked(t *testing.T) {
	e := echo.New()
	New().Routes(e.Group("/api/v1"))
	if got := len(e.Routes()); got != 1 {
		t.Fatalf("%d routes, want 1", got)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/mpvcore/insight/character/42", nil))
	want := `{"error":"MpvCore: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	if rec.Code != http.StatusNotImplemented || rec.Body.String() != want {
		t.Fatalf("= %d %q, want 501 %q", rec.Code, rec.Body.String(), want)
	}
}

func TestInSightIsSwitchedOff(t *testing.T) {
	d, err := New().InSight().GetCharacterInfo(context.Background(), 42)
	if d != nil || !errors.Is(err, parking.ErrParked) {
		t.Fatalf("GetCharacterInfo = %v, %v; want nil, ErrParked", d, err)
	}
}

func TestLifecycle(t *testing.T) {
	m := New()
	if m.Name() != "mpvcore" || !m.Parked() {
		t.Fatalf("name %q parked %v", m.Name(), m.Parked())
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
