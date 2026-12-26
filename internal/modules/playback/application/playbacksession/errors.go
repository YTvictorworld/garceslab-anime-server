package playbacksession

import (
	"errors"
	"fmt"
	"net/http"
)

// The error codes of the plan's API (§8.5). An Error carries its code, its status and the text
// people read; httpx answers it as a structured error (errorCode, retryable).
const (
	CodeSourceExpired         = "SOURCE_EXPIRED"
	CodeSourceUnreadable      = "SOURCE_UNREADABLE"
	CodeSessionEnded          = "SESSION_ENDED"
	CodeConversionUnavailable = "CONVERSION_UNAVAILABLE"
	CodeBadRequest            = "PLAYBACK_BAD_REQUEST"
	CodePlaybackChanged       = "PLAYBACK_CHANGED"
	CodeTranscodeBusy         = "TRANSCODE_BUSY"
	CodeServerTooHot          = "SERVER_TOO_HOT"
	CodeSegmentFailed         = "SEGMENT_FAILED"
)

var (
	// ErrSourceExpired is a debrid link that no longer works (the adapters wrap it).
	ErrSourceExpired = errors.New("the link to this episode expired")
	// ErrSourceUnreadable is a debrid file that couldn't be read for another reason.
	ErrSourceUnreadable = errors.New("the episode's file couldn't be read")
	// ErrSessionEnded is a session that doesn't exist (any more), or isn't the caller's: the
	// same answer, so a session id tells nothing to another viewer.
	ErrSessionEnded = errors.New("this playback ended")
	// ErrConversionBusy: every conversion slot is taken (and the queue's wait ran out).
	ErrConversionBusy = errors.New("every conversion slot is in use")
	// ErrConversionHot: the machine is too hot to start a conversion.
	ErrConversionHot = errors.New("the server is too hot to convert video")
	// ErrConversionUnavailable: no GPU, the self-check failed, or the limit is 0 (the error's
	// text after it says why, in plain words).
	ErrConversionUnavailable = errors.New("video conversion is unavailable")
	// ErrNotFound is a path of a session that doesn't exist (an unknown quality, track or
	// segment name).
	ErrNotFound = errors.New("not found")
)

// Error is a failure in plain words, with its code.
type Error struct {
	Code      string
	Status    int
	Retryable bool
	Message   string
	Err       error
}

func (e *Error) Error() string     { return e.Message }
func (e *Error) Unwrap() error     { return e.Err }
func (e *Error) ErrorCode() string { return e.Code }
func (e *Error) IsRetryable() bool { return e.Retryable }
func (e *Error) ErrorDetails() any { return nil }
func (e *Error) HTTPStatus() int   { return e.Status }

func sourceError(err error) *Error {
	if errors.Is(err, ErrSourceExpired) {
		return &Error{Code: CodeSourceExpired, Status: http.StatusGone, Retryable: false,
			Message: "The link to this episode expired. Press play again.", Err: err}
	}
	return &Error{Code: CodeSourceUnreadable, Status: http.StatusBadGateway, Retryable: true,
		Message: "The server couldn't read this episode's file. Try another release.", Err: err}
}

func sessionEnded() *Error {
	return &Error{Code: CodeSessionEnded, Status: http.StatusNotFound, Message: "This playback ended. Press play again.", Err: ErrSessionEnded}
}

// conversionUnavailable is the answer when the device can play neither the file nor a
// repackaged copy of it, and the server can't convert the video (step 12 isn't there yet).
func conversionUnavailable(reason string) *Error {
	return &Error{Code: CodeConversionUnavailable, Status: http.StatusServiceUnavailable,
		Message: fmt.Sprintf("This server can't convert video right now, and this release's video (%s) can't play on this device. Pick another release.", reason),
		Err:     errors.New("conversion unavailable")}
}

func badRequest(msg string, err error) *Error {
	return &Error{Code: CodeBadRequest, Status: http.StatusBadRequest, Message: msg, Err: err}
}

// playbackChanged answers a request that raced with a patch (the session's new link replaces it):
// asking again with the new link works.
func playbackChanged(err error) *Error {
	return &Error{Code: CodePlaybackChanged, Status: http.StatusConflict, Retryable: true,
		Message: "This playback just changed. Trying again.", Err: err}
}

// segmentFailed answers any other failure of the converter in plain words; its own text (which
// may name files or ffmpeg's output) is kept for errors.Is and never written to the client.
func segmentFailed(err error) *Error {
	return &Error{Code: CodeSegmentFailed, Status: http.StatusInternalServerError, Retryable: true,
		Message: "The server couldn't prepare this part of the episode. Try again.", Err: err}
}

func transcodeBusy(err error) *Error {
	return &Error{Code: CodeTranscodeBusy, Status: http.StatusServiceUnavailable, Retryable: true,
		Message: "The server is already converting as many videos as it can. Try again in a few minutes, or pick another release.", Err: err}
}

func serverTooHot(err error) *Error {
	return &Error{Code: CodeServerTooHot, Status: http.StatusServiceUnavailable, Retryable: true,
		Message: "The server is too hot to convert video right now. Try again in a few minutes, or pick another release.", Err: err}
}

// The notices of a conversion that couldn't start while the original plays (plan §4.4).
const (
	noticeBusy        = "The server is converting other videos right now, so this plays at the original quality."
	noticeHot         = "The server is too hot to convert video right now, so this plays at the original quality."
	noticeUnavailable = "This server can't make lower qualities right now."
)
