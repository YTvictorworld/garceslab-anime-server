package nakama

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
		{http.MethodGet, "/api/v1/nakama/ws"},
		{http.MethodPost, "/api/v1/nakama/message"},
		{http.MethodPost, "/api/v1/nakama/reconnect"},
		{http.MethodPost, "/api/v1/nakama/cleanup"},
		{http.MethodGet, "/api/v1/nakama/room/available"},
		{http.MethodPost, "/api/v1/nakama/room/create"},
		{http.MethodPost, "/api/v1/nakama/room/disconnect"},
		{http.MethodGet, "/api/v1/nakama/host/anime/library"},
		{http.MethodGet, "/api/v1/nakama/host/anime/library/shared"},
		{http.MethodGet, "/api/v1/nakama/host/anime/library/files/21"},
		{http.MethodGet, "/api/v1/nakama/host/anime/library/files"},
		{http.MethodPost, "/api/v1/nakama/play"},
		{http.MethodGet, "/api/v1/nakama/host/torrentstream/stream"},
		{http.MethodHead, "/api/v1/nakama/host/torrentstream/stream"},
		{http.MethodGet, "/api/v1/nakama/host/anime/library/stream"},
		{http.MethodHead, "/api/v1/nakama/host/anime/library/stream"},
		{http.MethodGet, "/api/v1/nakama/host/debridstream/stream"},
		{http.MethodHead, "/api/v1/nakama/host/debridstream/stream"},
		{http.MethodGet, "/api/v1/nakama/host/debridstream/url"},
		{http.MethodGet, "/api/v1/nakama/stream"},
		{http.MethodHead, "/api/v1/nakama/stream"},
		{http.MethodPost, "/api/v1/nakama/watch-party/create"},
		{http.MethodPost, "/api/v1/nakama/watch-party/join"},
		{http.MethodPost, "/api/v1/nakama/watch-party/leave"},
		{http.MethodPost, "/api/v1/nakama/watch-party/chat"},
	}
	if got := len(e.Routes()); got != len(routes) {
		t.Fatalf("%d routes, want %d", got, len(routes))
	}
	want := `{"error":"Nakama: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	for _, r := range routes {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(r[0], r[1], nil))
		body := rec.Body.String()
		if r[0] == http.MethodHead {
			body = want // a HEAD answer has no body
		}
		if rec.Code != http.StatusNotImplemented || body != want {
			t.Errorf("%s %s = %d %q, want 501 %q", r[0], r[1], rec.Code, rec.Body.String(), want)
		}
	}
}

func TestNakamaIsSwitchedOff(t *testing.T) {
	n := New().Nakama()
	ctx := context.Background()
	if err := n.ConnectToHost(ctx); !errors.Is(err, parking.ErrParked) {
		t.Errorf("ConnectToHost: %v", err)
	}
	if lib, err := n.HostAnimeLibrary(ctx); lib != nil || !errors.Is(err, parking.ErrParked) {
		t.Errorf("HostAnimeLibrary = %v, %v", lib, err)
	}
	if err := n.CreateWatchParty(ctx, nil); !errors.Is(err, parking.ErrParked) {
		t.Errorf("CreateWatchParty: %v", err)
	}
	if st, err := n.Status(ctx); st != nil || !errors.Is(err, parking.ErrParked) {
		t.Errorf("Status = %v, %v", st, err)
	}
}

func TestLifecycle(t *testing.T) {
	m := New()
	if m.Name() != "nakama" || !m.Parked() {
		t.Fatalf("name %q parked %v", m.Name(), m.Parked())
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
