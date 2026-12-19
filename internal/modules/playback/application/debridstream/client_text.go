package debridstream

// What clients read about a stream start: the owner wants the TV and the web never to learn
// which debrid service the server uses (domain.ClientText). The server's logs may name it.

import (
	"seanime/internal/modules/playback/domain"
	"seanime/internal/shared/logging"
)

// clientTextError is an error whose text went through domain.ClientText; it unwraps to the
// error it came from, so errors.Is and errors.As keep working.
type clientTextError struct {
	msg   string
	cause error
}

func (e *clientTextError) Error() string { return e.msg }
func (e *clientTextError) Unwrap() error { return e.cause }

// clientError is err as a client may read it: redacted (#272), without a link or the debrid
// service's name.
func clientError(err error) error {
	if err == nil {
		return nil
	}
	err = logging.RedactError(err)
	text := domain.ClientText(err.Error())
	if text == err.Error() {
		return err
	}
	return &clientTextError{msg: text, cause: err}
}
