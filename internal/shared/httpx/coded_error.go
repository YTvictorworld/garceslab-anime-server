package httpx

// Garceslab Anime: structured error answers (the contract decided in issue #14, migration of the
// older codes in #19). An error answer can carry, besides its text in "error":
//
//   - "errorCode": a stable machine code clients branch on instead of parsing the text;
//   - "retryable": whether asking again later can work (clients decide retries from it);
//   - "details": an optional object; new fields can be added without breaking clients.
//
// An answer without a Coded error in its error chain is unchanged: {"error": "…"} only. A module
// gives its own error type the code by implementing Coded (httpx knows no module); CodedError is
// a ready-made one.

// Coded is an error with a machine code. ErrorCode "" means none: answered like any error.
type Coded interface {
	error
	ErrorCode() string
	IsRetryable() bool
	// ErrorDetails is written as "details" when not nil.
	ErrorDetails() any
}

// StatusCoded is a Coded error with its own HTTP status (4xx or 5xx; else StatusCodeForError's).
type StatusCoded interface {
	Coded
	HTTPStatus() int
}

// RetryAfterCoded is an error that tells clients how long to wait before asking again: Error
// writes it as the Retry-After header (seconds) when > 0 (Garceslab Anime: a rate-limited search).
type RetryAfterCoded interface {
	error
	RetryAfterSeconds() int
}

// CodedError is an error answered with a machine code. Its Error() is the text clients read in
// "error"; Err, the cause, is for errors.Is and errors.As and is never written to the client.
type CodedError struct {
	// Status is the HTTP status of the answer (0: the one StatusCodeForError gives without it).
	Status    int
	Code      string
	Retryable bool
	// Details is written as "details" when not nil.
	Details any
	// Message is the text clients read in "error".
	Message string
	Err     error
}

func (e *CodedError) Error() string     { return e.Message }
func (e *CodedError) ErrorCode() string { return e.Code }
func (e *CodedError) IsRetryable() bool { return e.Retryable }
func (e *CodedError) ErrorDetails() any { return e.Details }
func (e *CodedError) HTTPStatus() int   { return e.Status }
func (e *CodedError) Unwrap() error     { return e.Err }
