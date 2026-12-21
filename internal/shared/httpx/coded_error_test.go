package httpx

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
)

// #151: an error with a machine code (CodedError) answers its status and "errorCode",
// "retryable" (also when false) and "details"; the text stays in "error".
func TestCodedError(t *testing.T) {
	cause := errors.New("the cause, never shown")
	coded := &CodedError{
		Status:    http.StatusInternalServerError,
		Code:      "FILE_LIST_PENDING",
		Retryable: true,
		Details:   map[string]bool{"canStartWithoutFile": true},
		Message:   "Not ready yet.",
		Err:       cause,
	}
	code, body := call(t, func(c echo.Context) error { return Error(c, coded) })
	want := `{"error":"Not ready yet.","errorCode":"FILE_LIST_PENDING","retryable":true,"details":{"canStartWithoutFile":true}}` + "\n"
	if code != http.StatusInternalServerError || body != want {
		t.Fatalf("got %d %q, want 500 %q", code, body, want)
	}
	if !errors.Is(coded, cause) {
		t.Fatal("the cause is not in the error chain")
	}

	// retryable false is written, details left out when nil, the status taken from the error,
	// also when it is wrapped.
	wrapped := fmt.Errorf("route: %w", &CodedError{Status: http.StatusConflict, Code: "BUSY", Message: "Busy."})
	code, body = call(t, func(c echo.Context) error { return Error(c, wrapped) })
	want = `{"error":"route: Busy.","errorCode":"BUSY","retryable":false}` + "\n"
	if code != http.StatusConflict || body != want {
		t.Fatalf("wrapped: got %d %q, want 409 %q", code, body, want)
	}

	// StatusError keeps its status and still writes the code.
	code, body = call(t, func(c echo.Context) error { return StatusError(c, http.StatusTeapot, coded) })
	if code != http.StatusTeapot || body != `{"error":"Not ready yet.","errorCode":"FILE_LIST_PENDING","retryable":true,"details":{"canStartWithoutFile":true}}`+"\n" {
		t.Fatalf("StatusError: got %d %q", code, body)
	}

	// Without a status or a code: answered like any error.
	code, body = call(t, func(c echo.Context) error { return Error(c, &CodedError{Message: "plain"}) })
	if code != http.StatusInternalServerError || body != `{"error":"plain"}`+"\n" {
		t.Fatalf("no code: got %d %q", code, body)
	}
}

// moduleError is a module's own error type with a machine code (Coded), without a status.
type moduleError struct{}

func (moduleError) Error() string     { return "not ready" }
func (moduleError) ErrorCode() string { return "NOT_READY" }
func (moduleError) IsRetryable() bool { return true }
func (moduleError) ErrorDetails() any { return nil }

// A module's Coded error gets its code without depending on httpx's types; without a status of
// its own it answers StatusCodeForError's (500).
func TestCodedInterface(t *testing.T) {
	code, body := call(t, func(c echo.Context) error { return Error(c, fmt.Errorf("route: %w", moduleError{})) })
	want := `{"error":"route: not ready","errorCode":"NOT_READY","retryable":true}` + "\n"
	if code != http.StatusInternalServerError || body != want {
		t.Fatalf("got %d %q, want 500 %q", code, body, want)
	}
}

type retryAfterError struct {
	CodedError
	seconds int
}

func (e *retryAfterError) RetryAfterSeconds() int { return e.seconds }

// Garceslab Anime: a RetryAfterCoded error (a rate-limited search) also writes Retry-After,
// also when wrapped; 0 writes none.
func TestErrorWritesRetryAfter(t *testing.T) {
	for _, tc := range []struct {
		seconds int
		want    string
	}{{42, "42"}, {0, ""}} {
		err := fmt.Errorf("route: %w", &retryAfterError{CodedError: CodedError{Status: http.StatusTooManyRequests, Code: "SEARCH_RATE_LIMITED", Retryable: true, Message: "Wait."}, seconds: tc.seconds})
		e := echo.New()
		rec := httptest.NewRecorder()
		c := e.NewContext(httptest.NewRequest(http.MethodGet, "/", nil), rec)
		if err := Error(c, err); err != nil {
			t.Fatal(err)
		}
		if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != tc.want {
			t.Fatalf("seconds %d: got %d, Retry-After %q, want 429 %q", tc.seconds, rec.Code, rec.Header().Get("Retry-After"), tc.want)
		}
	}
}
