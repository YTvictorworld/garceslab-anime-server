package report

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"seanime/internal/shared/parking"
	"testing"

	"github.com/labstack/echo/v4"
)

// Every old route is still there and answers 501 feature_parked; nothing else is mounted.
func TestRoutesAnswerFeatureParked(t *testing.T) {
	m := New()
	e := echo.New()
	m.Routes(e.Group("/api/v1"))
	routes := [][2]string{
		{http.MethodPost, "/api/v1/report/issue"},
		{http.MethodGet, "/api/v1/report/issue/download"},
		{http.MethodPost, "/api/v1/report/issue/decompress"},
	}
	if got := len(e.Routes()); got != len(routes) {
		t.Fatalf("%d routes, want %d", got, len(routes))
	}
	want := `{"error":"Issue reports: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	for _, r := range routes {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(r[0], r[1], nil))
		if rec.Code != http.StatusNotImplemented || rec.Body.String() != want {
			t.Errorf("%s %s = %d %q, want 501 %q", r[0], r[1], rec.Code, rec.Body.String(), want)
		}
	}
}

func TestReportsIsSwitchedOff(t *testing.T) {
	r := New().Reports()
	if err := r.Save(context.Background(), nil); !errors.Is(err, parking.ErrParked) {
		t.Fatalf("Save: %v, want ErrParked", err)
	}
	if got, ok := r.Saved(); got != nil || ok {
		t.Fatalf("Saved = %v, %v; want nothing", got, ok)
	}
}

func TestLifecycle(t *testing.T) {
	m := New()
	if m.Name() != "report" {
		t.Fatalf("name %q", m.Name())
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
