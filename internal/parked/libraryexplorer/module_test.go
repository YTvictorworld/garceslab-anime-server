package libraryexplorer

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
		{http.MethodGet, "/api/v1/library/explorer/file-tree"},
		{http.MethodPost, "/api/v1/library/explorer/file-tree/refresh"},
		{http.MethodPost, "/api/v1/library/explorer/directory-children"},
	}
	if got := len(e.Routes()); got != len(routes) {
		t.Fatalf("%d routes, want %d", got, len(routes))
	}
	want := `{"error":"Library explorer: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	for _, r := range routes {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(r[0], r[1], nil))
		if rec.Code != http.StatusNotImplemented || rec.Body.String() != want {
			t.Errorf("%s %s = %d %q, want 501 %q", r[0], r[1], rec.Code, rec.Body.String(), want)
		}
	}
}

func TestExplorerIsSwitchedOff(t *testing.T) {
	x := New().Explorer()
	ctx := context.Background()
	tree, err := x.FileTree(ctx)
	if tree != nil || !errors.Is(err, parking.ErrParked) {
		t.Errorf("FileTree = %v, %v; want nil, ErrParked", tree, err)
	}
	if err := x.Refresh(ctx); !errors.Is(err, parking.ErrParked) {
		t.Errorf("Refresh: %v", err)
	}
	if err := x.LoadDirectoryChildren(ctx, "/x"); !errors.Is(err, parking.ErrParked) {
		t.Errorf("LoadDirectoryChildren: %v", err)
	}
}

func TestLifecycle(t *testing.T) {
	m := New()
	if m.Name() != "libraryexplorer" {
		t.Fatalf("name %q", m.Name())
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
