package logging

import (
	"errors"
	"strings"
)

// Garceslab Anime (#363): what clients read instead of an extension's raw error. A failed
// extension call returns a dump of the script's error ("promise rejected: map[code:… name:…
// status:…]", "method smartSearch execution failed: …") that can name the service behind the
// extension; the server log keeps it, clients get ExtensionFailedText.

// ExtensionFailedText is the text clients read instead of an extension's raw error.
const ExtensionFailedText = "The release source returned an error. Try again in a moment."

// extensionDumpMarkers start the error text of a failed extension call: an async method whose
// promise was rejected, a synchronous method that threw.
var extensionDumpMarkers = []string{"promise rejected:", "execution failed:"}

// extensionError is an extension's raw error as clients read it; it unwraps to the original.
type extensionError struct{ cause error }

func (e *extensionError) Error() string { return ExtensionFailedText }
func (e *extensionError) Unwrap() error { return e.cause }

// IsExtensionDump reports whether text holds an extension's raw error.
func IsExtensionDump(text string) bool {
	for _, marker := range extensionDumpMarkers {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

// ClientError is err as a client may read it: redacted (RedactError), and ExtensionFailedText
// when it holds an extension's raw error. An error with its own client text (one implementing
// ErrorCode, such as a rate-limited search) is kept. errors.Is and errors.As still see the
// whole chain; nil stays nil.
func ClientError(err error) error {
	if err == nil {
		return nil
	}
	if coded, ok := errors.AsType[interface {
		error
		ErrorCode() string
	}](err); ok && coded.ErrorCode() != "" {
		return err
	}
	if IsExtensionDump(err.Error()) {
		return &extensionError{cause: err}
	}
	return RedactError(err)
}
