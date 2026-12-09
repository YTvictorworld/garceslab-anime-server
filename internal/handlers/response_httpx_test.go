package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/shared/httpx"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestSharedHTTPXAnswersLikeTheHandlers(t *testing.T) {
	// Garceslab Anime refactor S-06: handlers that move to a module answer through
	// internal/shared/httpx. Until the helpers here are gone, both must write the same status
	// and the same bytes, with the server's JSON serializer. (Comments inside the tests of this
	// folder: codegen reads every function with a doc comment here as an API endpoint.)
	type item struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	h := &Handler{}
	errs := []error{
		nil,
		errors.New("boom"),
		errors.New("UNAUTHENTICATED"),
		echo.NewHTTPError(http.StatusNotFound, "nope"),
		fmt.Errorf("wrapped: %w", echo.NewHTTPError(http.StatusForbidden)),
		&http.MaxBytesError{Limit: 1},
	}
	type pair struct {
		name        string
		old, shared func(echo.Context) error
	}
	pairs := []pair{
		{"data struct", func(c echo.Context) error { return h.RespondWithData(c, item{1, "a"}) },
			func(c echo.Context) error { return httpx.Data(c, item{1, "a"}) }},
		{"data nil", func(c echo.Context) error { return h.RespondWithData(c, nil) },
			func(c echo.Context) error { return httpx.Data(c, nil) }},
		{"data false", func(c echo.Context) error { return h.RespondWithData(c, false) },
			func(c echo.Context) error { return httpx.Data(c, false) }},
		{"data list", func(c echo.Context) error { return h.RespondWithData(c, []item{{2, "b"}}) },
			func(c echo.Context) error { return httpx.Data(c, []item{{2, "b"}}) }},
	}
	for _, err := range errs {
		pairs = append(pairs,
			pair{fmt.Sprintf("error %v", err), func(c echo.Context) error { return h.RespondWithError(c, err) },
				func(c echo.Context) error { return httpx.Error(c, err) }},
			pair{fmt.Sprintf("status error %v", err), func(c echo.Context) error { return h.RespondWithStatusError(c, 418, err) },
				func(c echo.Context) error { return httpx.StatusError(c, 418, err) }},
		)
	}

	e := echo.New()
	e.JSONSerializer = &core.CustomJSONSerializer{}
	run := func(respond func(echo.Context) error) (int, string) {
		rec := httptest.NewRecorder()
		if err := respond(e.NewContext(httptest.NewRequest(http.MethodGet, "/", nil), rec)); err != nil {
			t.Fatalf("respond: %v", err)
		}
		return rec.Code, rec.Body.String()
	}
	for _, p := range pairs {
		oldCode, oldBody := run(p.old)
		newCode, newBody := run(p.shared)
		if oldCode != newCode || oldBody != newBody {
			t.Errorf("%s: handlers answer %d %q, httpx answers %d %q", p.name, oldCode, oldBody, newCode, newBody)
		}
	}
}
