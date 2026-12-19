package logging

import (
	"errors"
	"net/url"
	"reflect"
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

// redactedError is an error whose text went through RedactText. It keeps the whole error it came
// from: errors.Is and errors.As look through that error's chain (a sentinel wrapped next to a
// *url.Error is still found, #278), but a *url.Error they find is a copy whose URL went through
// RedactURL. It has no Unwrap on purpose: errors.As would then reach the original *url.Error.
type redactedError struct {
	msg  string
	orig error
}

func (e *redactedError) Error() string { return e.msg }

// Is reports whether the original error's chain matches target.
func (e *redactedError) Is(target error) bool { return errors.Is(e.orig, target) }

// As finds target in the original error's chain, the way errors.As does, and hides the link of
// what it found: a *url.Error becomes a redacted copy; any other error put in an `error` (or
// compatible interface) target whose text holds a link becomes its RedactError.
func (e *redactedError) As(target any) bool {
	if !errors.As(e.orig, target) {
		return false
	}
	v := reflect.ValueOf(target).Elem()
	found, ok := v.Interface().(error)
	if !ok || found == nil {
		return true
	}
	var safe error
	if ue, isURLErr := found.(*url.Error); isURLErr {
		safe = &url.Error{Op: ue.Op, URL: RedactURL(ue.URL), Err: RedactError(ue.Err)}
	} else if v.Kind() == reflect.Interface {
		if r := RedactError(found); r != found {
			safe = r
		}
	}
	if safe != nil && reflect.TypeOf(safe).AssignableTo(v.Type()) {
		v.Set(reflect.ValueOf(safe))
	}
	return true
}

// RedactError returns err with a text that is safe to show and to log (RedactText; the text of
// every *url.Error in the chain, which holds the whole URL, shows only RedactURL). Only the text
// changes: errors.Is and errors.As still see the whole chain (errors.Is(err, context.Canceled),
// a caller's sentinel), and a *url.Error they find has its URL redacted. err is returned as it
// is when it needs no change; nil stays nil.
func RedactError(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := err.(*redactedError); ok {
		return err
	}
	msg := err.Error()
	urlErrs := collectURLErrors(err, nil)
	for _, ue := range urlErrs {
		// Replace the url.Error's own text first: its URL is quoted with %q, but a URL that
		// failed to parse can hold anything.
		safe := ue.Op + " " + strconv.Quote(RedactURL(ue.URL)) + ": " + errText(ue.Err)
		msg = strings.ReplaceAll(msg, ue.Error(), safe)
	}
	msg = RedactText(msg)
	if msg == err.Error() && len(urlErrs) == 0 {
		return err
	}
	return &redactedError{msg: msg, orig: err}
}

// collectURLErrors appends every *url.Error in err's tree (Unwrap() error and Unwrap() []error).
func collectURLErrors(err error, out []*url.Error) []*url.Error {
	for err != nil {
		if ue, ok := err.(*url.Error); ok {
			out = append(out, ue)
		}
		switch u := err.(type) {
		case interface{ Unwrap() []error }:
			for _, e := range u.Unwrap() {
				out = collectURLErrors(e, out)
			}
			return out
		case interface{ Unwrap() error }:
			err = u.Unwrap()
		default:
			return out
		}
	}
	return out
}

func errText(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}
