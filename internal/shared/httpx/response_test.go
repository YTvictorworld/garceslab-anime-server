package httpx

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
)

func call(t *testing.T, respond func(echo.Context) error) (int, string) {
	t.Helper()
	e := echo.New()
	rec := httptest.NewRecorder()
	c := e.NewContext(httptest.NewRequest(http.MethodGet, "/", nil), rec)
	if err := respond(c); err != nil {
		t.Fatalf("respond: %v", err)
	}
	return rec.Code, rec.Body.String()
}

func TestData(t *testing.T) {
	code, body := call(t, func(c echo.Context) error { return Data(c, map[string]int{"n": 1}) })
	if code != http.StatusOK || body != "{\"data\":{\"n\":1}}\n" {
		t.Fatalf("got %d %q", code, body)
	}
	// An empty value leaves "data" out, as the old handlers do (omitempty).
	_, body = call(t, func(c echo.Context) error { return Data(c, nil) })
	if body != "{}\n" {
		t.Fatalf("nil data: got %q", body)
	}
}

func TestError(t *testing.T) {
	code, body := call(t, func(c echo.Context) error { return Error(c, errors.New("boom")) })
	if code != http.StatusInternalServerError || body != "{\"error\":\"boom\"}\n" {
		t.Fatalf("got %d %q", code, body)
	}
	code, body = call(t, func(c echo.Context) error { return Error(c, nil) })
	if code != http.StatusInternalServerError || body != "{\"error\":\"Unknown error\"}\n" {
		t.Fatalf("nil error: got %d %q", code, body)
	}
	code, body = call(t, func(c echo.Context) error { return StatusError(c, http.StatusTeapot, errors.New("tea")) })
	if code != http.StatusTeapot || body != "{\"error\":\"tea\"}\n" {
		t.Fatalf("StatusError: got %d %q", code, body)
	}
}

func TestStatusCodeForError(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{nil, http.StatusInternalServerError},
		{errors.New("boom"), http.StatusInternalServerError},
		{echo.NewHTTPError(http.StatusNotFound, "nope"), http.StatusNotFound},
		{fmt.Errorf("wrapped: %w", echo.NewHTTPError(http.StatusForbidden)), http.StatusForbidden},
		{echo.NewHTTPError(http.StatusFound), http.StatusInternalServerError}, // not an error code
		{&http.MaxBytesError{Limit: 1}, http.StatusRequestEntityTooLarge},
		{errors.New(" unauthenticated "), http.StatusUnauthorized},
	}
	for _, tc := range cases {
		if got := StatusCodeForError(tc.err); got != tc.want {
			t.Errorf("StatusCodeForError(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}
