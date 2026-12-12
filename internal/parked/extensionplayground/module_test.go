package extensionplayground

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
	m := New()
	e := echo.New()
	m.Routes(e.Group("/api/v1"))
	if got := len(e.Routes()); got != 1 {
		t.Fatalf("%d routes, want 1", got)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/extensions/playground/run", nil))
	want := `{"error":"Extension playground: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	if rec.Code != http.StatusNotImplemented || rec.Body.String() != want {
		t.Fatalf("POST = %d %q, want 501 %q", rec.Code, rec.Body.String(), want)
	}
}

func TestPlaygroundIsSwitchedOff(t *testing.T) {
	res, err := New().Playground().Run(context.Background(), nil)
	if res != nil || !errors.Is(err, parking.ErrParked) {
		t.Fatalf("Run = %v, %v; want nil, ErrParked", res, err)
	}
}

func TestLifecycle(t *testing.T) {
	m := New()
	if m.Name() != "extensionplayground" || !m.Parked() {
		t.Fatalf("name %q, parked %v", m.Name(), m.Parked())
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
