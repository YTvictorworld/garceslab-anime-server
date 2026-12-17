package mediaplayers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"seanime/internal/shared/parking"
	"testing"

	"github.com/labstack/echo/v4"
)

// Every old route is still there and answers 501 feature_parked; nothing else is mounted. The
// manual tracking routes and sync-current-progress are not here: they stay in internal/handlers
// for the TV's direct play.
func TestRoutesAnswerFeatureParked(t *testing.T) {
	m := New()
	e := echo.New()
	m.Routes(e.Group("/api/v1"))
	routes := [][2]string{
		{http.MethodPost, "/api/v1/media-player/start"},
		{http.MethodPost, "/api/v1/playback-manager/play"},
		{http.MethodPost, "/api/v1/playback-manager/play-random"},
		{http.MethodPost, "/api/v1/playback-manager/next-episode"},
		{http.MethodGet, "/api/v1/playback-manager/next-episode"},
		{http.MethodPost, "/api/v1/playback-manager/autoplay-next-episode"},
		{http.MethodPost, "/api/v1/playback-manager/start-playlist"},
		{http.MethodPost, "/api/v1/playback-manager/playlist-next"},
		{http.MethodPost, "/api/v1/playback-manager/cancel-playlist"},
	}
	if got := len(e.Routes()); got != len(routes) {
		t.Fatalf("%d routes, want %d", got, len(routes))
	}
	want := `{"error":"Desktop media players: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	for _, r := range routes {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(r[0], r[1], nil))
		if rec.Code != http.StatusNotImplemented || rec.Body.String() != want {
			t.Errorf("%s %s = %d %q, want 501 %q", r[0], r[1], rec.Code, rec.Body.String(), want)
		}
	}
}

func TestPlayerIsSwitchedOff(t *testing.T) {
	p := New().Player()
	ctx := context.Background()
	for name, err := range map[string]error{
		"Start":  p.Start(ctx),
		"Play":   p.Play(ctx, "/x.mkv"),
		"Append": p.Append(ctx, "/x.mkv"),
		"Stream": p.Stream(ctx, "http://x", "title"),
		"Pause":  p.Pause(ctx),
		"Resume": p.Resume(ctx),
		"SeekTo": p.SeekTo(ctx, 10),
		"Stop":   p.Stop(ctx),
	} {
		if !errors.Is(err, parking.ErrParked) {
			t.Errorf("%s: %v, want ErrParked", name, err)
		}
	}
	status, ok, err := p.Status(ctx)
	if status != nil || ok || !errors.Is(err, parking.ErrParked) {
		t.Errorf("Status = %v, %v, %v; want nil, false, ErrParked", status, ok, err)
	}
}

func TestManualTrackingIsSwitchedOff(t *testing.T) {
	tr := New().ManualTracking()
	ctx := context.Background()
	if err := tr.Start(ctx, "client", 1, 1); !errors.Is(err, parking.ErrParked) {
		t.Errorf("Start: %v", err)
	}
	if id, err := tr.SyncProgress(ctx); id != 0 || !errors.Is(err, parking.ErrParked) {
		t.Errorf("SyncProgress = %d, %v", id, err)
	}
	if err := tr.Cancel(ctx); !errors.Is(err, parking.ErrParked) {
		t.Errorf("Cancel: %v", err)
	}
}

func TestLifecycle(t *testing.T) {
	m := New()
	if m.Name() != "mediaplayers" || !m.Parked() {
		t.Fatalf("name %q parked %v", m.Name(), m.Parked())
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
