package parking

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestError(t *testing.T) {
	err := Error("Discord rich presence")
	if !errors.Is(err, ErrParked) {
		t.Fatalf("Error doesn't wrap ErrParked: %v", err)
	}
	if got, want := err.Error(), "Discord rich presence: this feature is parked in Garceslab Anime"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// The exact answer of a parked route: the web and the TV app read "error"; "code" tells them
// the feature is parked.
func TestRespond(t *testing.T) {
	e := echo.New()
	rec := httptest.NewRecorder()
	c := e.NewContext(httptest.NewRequest(http.MethodPost, "/api/v1/discord/presence/cancel", nil), rec)
	if err := Respond(c, "Discord rich presence"); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status %d, want 501", rec.Code)
	}
	if got, want := rec.Header().Get(echo.HeaderContentType), echo.MIMEApplicationJSON; got != want {
		t.Fatalf("content type %q, want %q", got, want)
	}
	want := `{"error":"Discord rich presence: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	if rec.Body.String() != want {
		t.Fatalf("body %q, want %q", rec.Body.String(), want)
	}
}
