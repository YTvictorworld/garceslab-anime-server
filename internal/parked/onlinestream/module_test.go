package onlinestream

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"seanime/internal/shared/parking"
	"testing"

	"github.com/labstack/echo/v4"
)

func serve(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	e := echo.New()
	New().Routes(e.Group("/api/v1"))
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

// The routes the TV app's "Online" tab calls by itself answer an empty result; every other route
// answers 501 feature_parked.
func TestRoutes(t *testing.T) {
	e := echo.New()
	New().Routes(e.Group("/api/v1"))
	if got := len(e.Routes()); got != 7 {
		t.Fatalf("%d routes, want 7", got)
	}
	empty := map[string]string{
		"/api/v1/onlinestream/episode-list": `{"data":{"episodes":[],"media":null}}` + "\n",
		"/api/v1/onlinestream/get-mapping":  `{"data":{"animeId":null}}` + "\n",
	}
	for path, want := range empty {
		rec := serve(t, http.MethodPost, path)
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("POST %s = %d %q, want 200 %q", path, rec.Code, rec.Body.String(), want)
		}
	}
	parked := `{"error":"Online streaming: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	for _, r := range [][2]string{
		{http.MethodPost, "/api/v1/onlinestream/episode-source"},
		{http.MethodDelete, "/api/v1/onlinestream/cache"},
		{http.MethodPost, "/api/v1/onlinestream/search"},
		{http.MethodPost, "/api/v1/onlinestream/manual-mapping"},
		{http.MethodPost, "/api/v1/onlinestream/remove-mapping"},
	} {
		rec := serve(t, r[0], r[1])
		if rec.Code != http.StatusNotImplemented || rec.Body.String() != parked {
			t.Errorf("%s %s = %d %q, want 501 %q", r[0], r[1], rec.Code, rec.Body.String(), parked)
		}
	}
}

func TestOnlineStreamingIsSwitchedOff(t *testing.T) {
	o := New().OnlineStreaming()
	ctx := context.Background()
	l, err1 := o.EpisodeList(ctx, 1, "p", false)
	s, err2 := o.EpisodeSource(ctx, 1, "p", 1, false)
	_, err3 := o.Mapping(ctx, "p", 1)
	for i, err := range []error{err1, err2, err3} {
		if !errors.Is(err, parking.ErrParked) {
			t.Errorf("call %d: %v, want ErrParked", i, err)
		}
	}
	if l != nil || s != nil {
		t.Errorf("values from a switched-off implementation: %v %v", l, s)
	}
	m := New()
	if m.Name() != "onlinestream" || !m.Parked() || m.Start(ctx) != nil || m.Stop(ctx) != nil {
		t.Error("lifecycle")
	}
}
