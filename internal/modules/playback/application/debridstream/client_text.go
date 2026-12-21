package debridstream

// What clients read about a stream start: the owner wants the TV and the web never to learn
// which debrid service the server uses (domain.ClientText). The server's logs may name it.

import (
	"errors"
	"fmt"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/shared/logging"
	"strings"
)

// clientTextError is an error whose text went through domain.ClientText; it unwraps to the
// error it came from, so errors.Is and errors.As keep working.
type clientTextError struct {
	msg   string
	cause error
}

func (e *clientTextError) Error() string { return e.msg }
func (e *clientTextError) Unwrap() error { return e.cause }

const (
	// extensionRejection starts the error of an extension call whose promise was rejected.
	extensionRejection = "promise rejected:"
	// extensionFailedText is what clients read instead of an extension's raw rejection.
	extensionFailedText = "The release source returned an error. Try again in a moment."
)

// clientError is err as a client may read it: redacted (#272), without a link or the debrid
// service's name.
func clientError(err error) error {
	if err == nil {
		return nil
	}
	err = logging.RedactError(err)
	// Garceslab Anime: an extension's raw rejection ("promise rejected: map[code:… status:…]")
	// is never shown; the server log has it.
	if strings.Contains(err.Error(), extensionRejection) {
		return &clientTextError{msg: extensionFailedText, cause: err}
	}
	text := domain.ClientText(err.Error())
	if text == err.Error() {
		return err
	}
	return &clientTextError{msg: text, cause: err}
}

// codedError is an error with a machine code for clients (httpx.Coded's methods; a
// rate-limited release search is SEARCH_RATE_LIMITED).
type codedError interface {
	error
	ErrorCode() string
	IsRetryable() bool
}

// clientCode is the coded error in err's chain, if it has a code.
func clientCode(err error) (codedError, bool) {
	coded, ok := errors.AsType[codedError](err)
	return coded, ok && coded.ErrorCode() != ""
}

// failedState is the "failed" stream state of a step that failed with shown (a clientError):
// a coded error gives its own text and code (Garceslab Anime: "Too many searches right now…",
// not "Failed to select best torrent, …"); any other "<step>, <shown>", as before (the TV's
// "not found" card matches "no torrents found" in it).
func failedState(torrentName, step string, shown error) StreamState {
	if coded, ok := clientCode(shown); ok {
		retryable := coded.IsRetryable()
		return StreamState{Status: StreamStatusFailed, TorrentName: torrentName, Message: coded.Error(), ErrorCode: coded.ErrorCode(), Retryable: &retryable}
	}
	return StreamState{Status: StreamStatusFailed, TorrentName: torrentName, Message: fmt.Sprintf("%s, %v", step, shown)}
}

// startError is the error a start returns (the HTTP answer) for a step that failed with shown
// (a clientError, which unwraps to the original error): a coded error as it is, so the answer
// has its text, code and status; any other one with prefix.
func startError(prefix string, shown error) error {
	if _, ok := clientCode(shown); ok {
		return shown
	}
	return fmt.Errorf("%s: %w", prefix, shown)
}
