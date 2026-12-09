package httpx

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
)

// Response is the body of every API answer: {"data": …} on success, {"error": "…"} on failure.
// The web and the TV read this shape, so it must not change.
type Response[R any] struct {
	Error string `json:"error,omitempty"`
	Data  R      `json:"data,omitempty"`
}

// Data answers 200 with {"data": data}.
func Data(c echo.Context, data any) error {
	return c.JSON(http.StatusOK, Response[any]{Data: data})
}

// Error answers {"error": err} with the status code StatusCodeForError gives.
func Error(c echo.Context, err error) error {
	return c.JSON(StatusCodeForError(err), errorResponse(err))
}

// StatusError answers {"error": err} with the given status code.
func StatusError(c echo.Context, code int, err error) error {
	return c.JSON(code, errorResponse(err))
}

func errorResponse(err error) Response[any] {
	if err == nil {
		return Response[any]{Error: "Unknown error"}
	}
	return Response[any]{Error: err.Error()}
}

// StatusCodeForError is the status code of an error answer: the code of an *echo.HTTPError
// (4xx or 5xx), 413 for a body over the size limit, 401 for "UNAUTHENTICATED", else 500.
func StatusCodeForError(err error) int {
	if err == nil {
		return http.StatusInternalServerError
	}
	if echoErr, ok := errors.AsType[*echo.HTTPError](err); ok && echoErr.Code >= 400 && echoErr.Code < 600 {
		return echoErr.Code
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return http.StatusRequestEntityTooLarge
	}
	if strings.EqualFold(strings.TrimSpace(err.Error()), "UNAUTHENTICATED") {
		return http.StatusUnauthorized
	}
	return http.StatusInternalServerError
}
