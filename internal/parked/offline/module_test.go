package offline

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
		{http.MethodGet, "/api/v1/local/track"},
		{http.MethodPost, "/api/v1/local/track"},
		{http.MethodDelete, "/api/v1/local/track"},
		{http.MethodGet, "/api/v1/local/track/21/anime"},
		{http.MethodPost, "/api/v1/local/local"},
		{http.MethodGet, "/api/v1/local/queue"},
		{http.MethodPost, "/api/v1/local/anilist"},
		{http.MethodPost, "/api/v1/local/updated"},
		{http.MethodGet, "/api/v1/local/updated"},
		{http.MethodGet, "/api/v1/local/storage/size"},
		{http.MethodPost, "/api/v1/local/sync-simulated-to-anilist"},
		{http.MethodPost, "/api/v1/local/offline"},
	}
	if got := len(e.Routes()); got != len(routes) {
		t.Fatalf("%d routes, want %d", got, len(routes))
	}
	want := `{"error":"Offline mode: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	for _, r := range routes {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(r[0], r[1], nil))
		if rec.Code != http.StatusNotImplemented || rec.Body.String() != want {
			t.Errorf("%s %s = %d %q, want 501 %q", r[0], r[1], rec.Code, rec.Body.String(), want)
		}
	}
}

func TestOfflineModeIsSwitchedOff(t *testing.T) {
	o := New().OfflineMode()
	ctx := context.Background()
	items, err := o.TrackedMedia(ctx)
	q, qerr := o.QueueState(ctx)
	for name, e := range map[string]error{
		"SetOffline": o.SetOffline(ctx, true), "TrackedMedia": err, "Track": o.Track(ctx, 1, "anime"),
		"Untrack": o.Untrack(ctx, 1, "anime"), "Synchronize": o.Synchronize(ctx), "QueueState": qerr,
		"SendChangesToAnilist": o.SendChangesToAnilist(ctx),
	} {
		if !errors.Is(e, parking.ErrParked) {
			t.Errorf("%s: %v, want ErrParked", name, e)
		}
	}
	if items != nil || q != nil {
		t.Errorf("values from a switched-off implementation: %v %v", items, q)
	}
}

func TestLifecycle(t *testing.T) {
	m := New()
	if m.Name() != "offline" || !m.Parked() {
		t.Fatalf("name %q, parked %v", m.Name(), m.Parked())
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
