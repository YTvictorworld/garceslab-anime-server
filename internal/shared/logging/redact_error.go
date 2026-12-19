package logging

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Error texts can carry a provider's link: Go's HTTP client and url.Parse put the whole URL in
// their errors (`Get "https://api.example.com/dl?token=…": EOF`), and a debrid service's links
// carry the user's API key. RedactError and RedactText keep such text safe to show to people
// (the TV, the web, a plugin) and to log (#272).

var (
	// A double-quoted string that holds a URL: Go quotes the URL in url.Error and %q, and the
	// quotes are what bound it when the URL itself holds spaces (a failed url.Parse).
	quotedURLPattern = regexp.MustCompile(`"[a-zA-Z][a-zA-Z0-9+.\-]*://(?:[^"\\]|\\.)*"`)
	// A bare URL, up to the first space or quote.
	bareURLPattern = regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]+`)
	// Secrets outside a URL: "token=…", "apikey=…", "Bearer …".
	secretParamPattern = regexp.MustCompile(`(?i)\b(token|access_token|api_?key|apitoken|auth|authorization|key|secret|password|passkey)=[^&\s"']+`)
	bearerPattern      = regexp.MustCompile(`(?i)\b(bearer)\s+[A-Za-z0-9._~+/=\-]+`)
)

// RedactText returns text with every URL in it reduced to RedactURL (scheme and host: no user
// name, password, path, query or fragment) and with token-like parameters and bearer tokens
// replaced by Hidden.
func RedactText(text string) string {
	if text == "" {
		return text
	}
	text = quotedURLPattern.ReplaceAllStringFunc(text, func(q string) string {
		raw, err := strconv.Unquote(q)
		if err != nil {
			raw = strings.Trim(q, `"`)
		}
		return strconv.Quote(RedactURL(raw))
	})
	text = bareURLPattern.ReplaceAllStringFunc(text, func(u string) string {
		if strings.HasSuffix(u, "…") || strings.HasSuffix(u, "://") {
			return u // already redacted above
		}
		return RedactURL(u)
	})
	text = secretParamPattern.ReplaceAllString(text, "${1}="+Hidden)
	text = bearerPattern.ReplaceAllString(text, "${1} "+Hidden)
	return text
}

// redactedError is an error whose text went through RedactText. It unwraps to the error it
// came from (without the *url.Error, see RedactError), so errors.Is and errors.As keep working.
type redactedError struct {
	msg   string
	cause error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.cause }

// RedactError returns err with a text that is safe to show and to log (RedactText). A
// *url.Error in the chain (the HTTP client's or url.Parse's error, which holds the whole URL) is
// replaced by its own cause: errors.Is(err, context.Canceled) still holds, but no caller can
// reach the URL through errors.As. err is returned as it is when it needs no change; nil stays
// nil.
func RedactError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := err.(*redactedError); ok {
		return err
	}
	msg := err.Error()
	cause := err
	var ue *url.Error
	if errors.As(err, &ue) {
		// Replace the url.Error's own text first: its URL is quoted with %q, but a URL that
		// failed to parse can hold anything.
		safe := ue.Op + " " + strconv.Quote(RedactURL(ue.URL)) + ": " + errText(ue.Err)
		msg = strings.Replace(msg, ue.Error(), safe, 1)
		cause = ue.Err
	}
	msg = RedactText(msg)
	if msg == err.Error() && cause == err {
		return err
	}
	return &redactedError{msg: msg, cause: cause}
}

func errText(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}
