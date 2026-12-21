package httpx

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"
)

// Response is the body of every API answer: {"data": …} on success, {"error": "…"} on failure.
// The web and the TV read this shape, so it must not change. An error with a machine code
// (Coded) also fills "errorCode", "retryable" and "details"; they are left out otherwise.
type Response[R any] struct {
	Error     string `json:"error,omitempty"`
	ErrorCode string `json:"errorCode,omitempty"`
	Retryable *bool  `json:"retryable,omitempty"`
	Details   any    `json:"details,omitempty"`
	Data      R      `json:"data,omitempty"`
}

// Data answers 200 with {"data": data}.
func Data(c echo.Context, data any) error {
	return c.JSON(http.StatusOK, Response[any]{Data: data})
}

// Error answers {"error": err} with the status code StatusCodeForError gives, and the
// Retry-After header of a RetryAfterCoded error.
func Error(c echo.Context, err error) error {
	if ra, ok := errors.AsType[RetryAfterCoded](err); ok && ra.RetryAfterSeconds() > 0 {
		c.Response().Header().Set("Retry-After", strconv.Itoa(ra.RetryAfterSeconds()))
	}
	return c.JSON(StatusCodeForError(err), ErrorResponse(err))
}

// StatusError answers {"error": err} with the given status code.
func StatusError(c echo.Context, code int, err error) error {
	return c.JSON(code, ErrorResponse(err))
}

// ErrorResponse is the body of an error answer: {"error": err}, plus the machine code fields
// when err wraps a Coded error.
func ErrorResponse(err error) Response[any] {
	if err == nil {
		return Response[any]{Error: "Unknown error"}
	}
	res := Response[any]{Error: err.Error()}
	if coded, ok := errors.AsType[Coded](err); ok && coded.ErrorCode() != "" {
		retryable := coded.IsRetryable()
		res.ErrorCode = coded.ErrorCode()
		res.Retryable = &retryable
		if details := coded.ErrorDetails(); details != nil {
			res.Details = details
		}
	}
	return res
}

// StatusCodeForError is the status code of an error answer: the status of a StatusCoded error (4xx or
// 5xx), the code of an *echo.HTTPError (4xx or 5xx), 413 for a body over the size limit, 401 for
// "UNAUTHENTICATED", else 500.
func StatusCodeForError(err error) int {
	if err == nil {
		return http.StatusInternalServerError
	}
	if coded, ok := errors.AsType[StatusCoded](err); ok && coded.HTTPStatus() >= 400 && coded.HTTPStatus() < 600 {
		return coded.HTTPStatus()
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
