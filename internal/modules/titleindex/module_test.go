package titleindex

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
)

func serve(t *testing.T, m *Module, path string) string {
	t.Helper()
	e := echo.New()
	m.Routes(e.Group("/api/v1"))
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: HTTP %d", path, rec.Code)
	}
	return rec.Body.String()
}

// Disabled: no index, the route answers an empty list and Start/Stop do nothing.
func TestModuleDisabled(t *testing.T) {
	m := New(Deps{Logger: zerolog.Nop(), DataDir: t.TempDir(), Config: Config{Disabled: true}})
	if m.Name() != "titleindex" || m.Service() != nil {
		t.Fatalf("name %q, service %v", m.Name(), m.Service())
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := serve(t, m, "/api/v1/search/suggest?q=bleach"); got != `{"data":[]}`+"\n" {
		t.Errorf("got %q", got)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Enabled: the index cached in <data dir>/title-index loads at Start (offline: no download) and
// the route searches it.
func TestModuleLoadsTheCachedIndex(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "title-index"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "title-index", FileName), compress(t, sampleDB), 0o644); err != nil {
		t.Fatal(err)
	}
	m := New(Deps{Logger: zerolog.Nop(), DataDir: dir, IsOffline: func() bool { return true }})
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop(context.Background()) })
	deadline := time.Now().Add(5 * time.Second)
	for m.manager.Index() == nil {
		if time.Now().After(deadline) {
			t.Fatal("the cached index wasn't loaded")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := ids(m.Service().Search("bleach", 1)); len(got) != 1 || got[0] != 269 {
		t.Errorf("search = %v", got)
	}
	if got := serve(t, m, "/api/v1/search/suggest?q=blend&limit=1"); got == `{"data":[]}`+"\n" {
		t.Errorf("the route found nothing: %q", got)
	}
}
