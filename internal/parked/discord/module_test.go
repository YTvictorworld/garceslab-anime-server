package discord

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
	paths := []string{
		"/api/v1/discord/presence/manga",
		"/api/v1/discord/presence/legacy-anime",
		"/api/v1/discord/presence/anime",
		"/api/v1/discord/presence/anime-update",
		"/api/v1/discord/presence/cancel",
	}
	if got := len(e.Routes()); got != len(paths) {
		t.Fatalf("%d routes, want %d", got, len(paths))
	}
	want := `{"error":"Discord rich presence: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	for _, p := range paths {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, p, nil))
		if rec.Code != http.StatusNotImplemented || rec.Body.String() != want {
			t.Errorf("POST %s = %d %q, want 501 %q", p, rec.Code, rec.Body.String(), want)
		}
	}
}

func TestPresenceIsSwitchedOff(t *testing.T) {
	p := New().Presence()
	for name, err := range map[string]error{
		"SetAnimeActivity":       p.SetAnimeActivity(nil),
		"UpdateAnimeActivity":    p.UpdateAnimeActivity(1, 2, false),
		"LegacySetAnimeActivity": p.LegacySetAnimeActivity(nil),
		"SetMangaActivity":       p.SetMangaActivity(nil),
		"SetCustomActivity":      p.SetCustomActivity(nil),
		"Close":                  p.Close(),
		"SetSettings":            p.SetSettings(nil),
		"SetUsername":            p.SetUsername("x"),
	} {
		if !errors.Is(err, parking.ErrParked) {
			t.Errorf("%s: %v, want ErrParked", name, err)
		}
	}
}

func TestLifecycle(t *testing.T) {
	m := New()
	if m.Name() != "discord" {
		t.Fatalf("name %q", m.Name())
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}
