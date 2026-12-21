package torrent

import (
	"errors"
	"net/http"
	"regexp"
	"time"
)

// Garceslab Anime: what clients read when a torrent provider's search fails. The provider is an
// extension; its errors are raw dumps ("promise rejected: map[code:RATE_LIMIT_EXCEEDED …
// status:429]") that can name the service behind it. Clients get a fixed, provider-neutral text
// with a machine code (the structured errors of #14, read by internal/shared/httpx); the raw
// error stays in the server log and in the error chain (Unwrap) for errors.Is and errors.As.

const (
	// ErrorCodeSearchRateLimited: the search service answered "too many requests" (or the
	// server is waiting out its cooldown after such an answer). Asking again later works.
	ErrorCodeSearchRateLimited = "SEARCH_RATE_LIMITED"
	// ErrorCodeSearchFailed: the provider's search failed for another reason.
	ErrorCodeSearchFailed = "SEARCH_FAILED"

	// SearchRateLimitedText is the text clients read for ErrorCodeSearchRateLimited.
	SearchRateLimitedText = "Too many searches right now. Wait a minute and try again."
	// SearchFailedText is the text clients read for ErrorCodeSearchFailed.
	SearchFailedText = "The release search failed. Try again in a moment."

	// searchRateLimitCooldown is how long the server stops asking a provider after it answered
	// "too many requests": every search for that provider (from any client, device or profile)
	// fails at once with ErrorCodeSearchRateLimited meanwhile, and cached results are still
	// served. The extension's error carries no Retry-After, so a fixed minute ("Wait a minute").
	searchRateLimitCooldown = 60 * time.Second
)

// rateLimitPattern matches a rate-limit answer in a provider's error text: an HTTP status
// 429 ("status:429", as in the extension's rejected promise), AIOStreams' code
// "RATE_LIMIT_EXCEEDED", or "Too Many Requests". A bare 429 or "rate limit" is not enough: a
// 404 whose detail names "anilist:429" is not a rate limit.
var rateLimitPattern = regexp.MustCompile(`(?i)\bstatus:\s*429\b|\bRATE_LIMIT_EXCEEDED\b|\btoo many requests\b`)

// SearchError is a provider's search failure as clients read it.
type SearchError struct {
	Code    string
	Message string
	// RetryAfter is how long until the provider may be asked again (rate limit only; 0: unknown).
	RetryAfter time.Duration
	// Err is the provider's raw error: logged, never written to a client.
	Err error
}

func (e *SearchError) Error() string     { return e.Message }
func (e *SearchError) Unwrap() error     { return e.Err }
func (e *SearchError) ErrorCode() string { return e.Code }
func (e *SearchError) IsRetryable() bool { return true }

// ErrorDetails gives the seconds to wait, when known.
func (e *SearchError) ErrorDetails() any {
	if e.RetryAfter <= 0 {
		return nil
	}
	return map[string]int{"retryAfterSeconds": retryAfterSeconds(e.RetryAfter)}
}

// HTTPStatus is 429 for a rate limit, 500 (as before) otherwise.
func (e *SearchError) HTTPStatus() int {
	if e.Code == ErrorCodeSearchRateLimited {
		return http.StatusTooManyRequests
	}
	return http.StatusInternalServerError
}

// RetryAfterSeconds is the Retry-After header's value (httpx writes it when > 0).
func (e *SearchError) RetryAfterSeconds() int {
	if e.Code != ErrorCodeSearchRateLimited || e.RetryAfter <= 0 {
		return 0
	}
	return retryAfterSeconds(e.RetryAfter)
}

func retryAfterSeconds(d time.Duration) int {
	s := int((d + time.Second - 1) / time.Second) // rounded up: never 0 while waiting
	if s < 1 {
		s = 1
	}
	return s
}

// IsSearchRateLimited reports whether err is (or wraps) a rate-limited search.
func IsSearchRateLimited(err error) bool {
	var se *SearchError
	return errors.As(err, &se) && se.Code == ErrorCodeSearchRateLimited
}

// isRateLimitError reports whether a provider's raw error means "too many requests".
func isRateLimitError(err error) bool {
	return err != nil && rateLimitPattern.MatchString(err.Error())
}

// newSearchRateLimitedError is the client error for a rate-limited provider.
func newSearchRateLimitedError(cause error, retryAfter time.Duration) *SearchError {
	return &SearchError{Code: ErrorCodeSearchRateLimited, Message: SearchRateLimitedText, RetryAfter: retryAfter, Err: cause}
}

// clientSearchError maps a provider's raw search error to the error clients read.
func clientSearchError(err error) error {
	if err == nil {
		return nil
	}
	var se *SearchError
	if errors.As(err, &se) {
		return err
	}
	if isRateLimitError(err) {
		return newSearchRateLimitedError(err, searchRateLimitCooldown)
	}
	return &SearchError{Code: ErrorCodeSearchFailed, Message: SearchFailedText, Err: err}
}
