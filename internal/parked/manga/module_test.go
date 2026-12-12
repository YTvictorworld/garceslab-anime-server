package manga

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

// Every parked route answers 501 feature_parked; the AniList list and entry routes are not here.
func TestRoutesAnswerFeatureParked(t *testing.T) {
	m := New()
	e := echo.New()
	m.Routes(e.Group("/api/v1"))
	routes := e.Routes()
	if len(routes) != 27 {
		t.Fatalf("%d routes, want 27", len(routes))
	}
	want := `{"error":"Manga reader: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	for _, r := range routes {
		for _, kept := range []string{"/anilist/", "/manga/collection", "/manga/entry/:id", "/update-progress"} {
			if strings.Contains(r.Path, kept) && !strings.HasSuffix(r.Path, "/entry/cache") {
				t.Errorf("%s %s is AniList data: it must stay in internal/handlers", r.Method, r.Path)
			}
		}
		path := strings.NewReplacer(":mediaId", "21", ":id", "21", ":path", "x").Replace(r.Path)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(r.Method, path, nil))
		if rec.Code != http.StatusNotImplemented || rec.Body.String() != want {
			t.Errorf("%s %s = %d %q, want 501 %q", r.Method, path, rec.Code, rec.Body.String(), want)
		}
	}
}

func TestReaderIsSwitchedOff(t *testing.T) {
	r := New().Reader()
	ctx := context.Background()
	c, err1 := r.Chapters(ctx, 1, "p")
	p, err2 := r.Pages(ctx, 1, "p", "c")
	for i, err := range []error{err1, err2, r.Download(ctx, nil)} {
		if !errors.Is(err, parking.ErrParked) {
			t.Errorf("call %d: %v, want ErrParked", i, err)
		}
	}
	if c != nil || p != nil {
		t.Error("values from a switched-off implementation")
	}
	m := New()
	if m.Name() != "manga" || !m.Parked() || m.Start(ctx) != nil || m.Stop(ctx) != nil {
		t.Error("lifecycle")
	}
}
