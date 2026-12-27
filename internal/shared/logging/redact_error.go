package logging

import (
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Error texts can carry a provider's link: Go's HTTP client and url.Parse put the whole URL in
// their errors (`Get "https://api.example.com/dl?token=…": EOF`), and a debrid service's links
// carry the user's API key. RedactError and RedactText keep such text safe to show to people
// (the TV, the web, a plugin) and to log (#272).

var (
	// A double-quoted string that holds a URL: Go quotes the URL in url.Error and %q, and the
	// quotes are what bound it when the URL itself holds spaces (a failed url.Parse).
	quotedURLPattern = regexp.MustCompile(`"[a-zA-Z][a-zA-Z0-9+.\-]*://(?:[^"\\]|\\.)*"`)
	// A URL whose slashes are escaped, as JSON may write them (`https:\/\/host\/path`).
	escapedURLPattern = regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.\-]*:\\/\\/[^\s"'<>]+`)
	// A bare URL, up to the first space or quote (trailing punctuation is given back, see
	// splitTrailing).
	bareURLPattern = regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]+`)
	// A magnet link: its trackers can carry a private tracker's passkey (RedactMagnet).
	magnetPattern = regexp.MustCompile(`(?i)\bmagnet:\?[^\s"'<>]+`)

	// The names of secret parameters. A bare "key" is not one: "sort key=title" is plain text.
	// The patterns below accept them after a "_" or "-" prefix too (id_token, x-api-key): the
	// "(^|[^A-Za-z0-9])" prefix stands for \b, which fails after "_".
	secretNames = `token|access_token|refresh_token|api[_-]?key|apitoken|api_token|auth|authorization|secret|client_secret|password|passkey`
	// "token=…" outside a URL; the value stops at "&", a space, a quote or closing punctuation.
	secretParamPattern = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9])(` + secretNames + `)=[^&\s"'<>)\],;]+`)
	// "?k=…" or "&k=…": the per-session secret of the server's loopback source (#100), a
	// one-letter name, so only as a query parameter.
	loopbackKeyPattern = regexp.MustCompile(`([?&])(k)=[^&\s"'<>)\],;]+`)
	// "token%3D…": a parameter URL-encoded inside another value; the value stops at "%26" (an
	// encoded "&"). The prefix stands for \b, which "%3Ftoken" doesn't have.
	encodedSecretParamPattern = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_]|%[0-9A-Fa-f]{2})(` + secretNames +
		`)(%3D)(?:[^%&\s"'<>)\],;]|%(?:[013-9A-Fa-f][0-9A-Fa-f]|2[0-57-9A-Fa-f]))+`)
	// A JSON member holding a secret: "token":"…" (or a value the truncation cut, up to the end).
	jsonSecretPattern = regexp.MustCompile(`(?i)"((?:[A-Za-z0-9]+[_-])*(?:` + secretNames + `))"(\s*:\s*)"(?:[^"\\]|\\.)*(?:"|$)`)
	// An Authorization header, with or without its scheme: "Authorization: Basic …".
	authorizationPattern = regexp.MustCompile(`(?i)\b((?:proxy-)?authorization)\s*:\s*(?:(bearer|basic|token|digest)\s+)?[^\s"',;)\]]+`)
	// Other secret headers and "name: value" pairs: "X-Api-Key: …", "api_key: …", "token: …".
	secretHeaderPattern = regexp.MustCompile(`(?i)(^|[^A-Za-z0-9])(x-api-key|x-auth-token|token|api[_-]?key|api[_-]?token|apitoken|access[_-]?token|refresh[_-]?token|client[_-]?secret|passkey|password)\s*:\s*[^\s"',;)\]]+`)
	// "Bearer …" or "Token …" outside a header; hidden only when the word after it looks like a
	// credential (looksLikeCredential), so "the bearer of bad news" stays as it is.
	schemeTokenPattern = regexp.MustCompile(`(?i)\b(bearer|token)(\s+)([A-Za-z0-9._~+/=\-]+)`)
)

// RedactText returns text with every URL in it reduced to RedactURL (scheme and host: no user
// name, password, path, query or fragment), JSON-escaped URLs included, every magnet link reduced
// to RedactMagnet (its info hash), and with secrets outside
// URLs replaced by Hidden: token-like parameters (also URL-encoded, "token%3D…"), JSON members
// ("token":"…"), Authorization and API key headers, and bearer tokens.
//
// Only the first maxRedactedText bytes are kept, and the cut is marked.
func RedactText(text string) string {
	if text == "" {
		return text
	}
	// Truncate first, then redact: the patterns cost about a microsecond per byte, and some
	// callers pass a whole answer body. A secret cut in two is handled by truncateForRedaction
	// and by the patterns that accept the end of the text.
	text, dropped := truncateForRedaction(text)
	text = redactText(text)
	if dropped > 0 {
		text += fmt.Sprintf(" …[truncated %d bytes]", dropped)
	}
	return text
}

func redactText(text string) string {
	// Magnet links first: a tracker URL inside one is part of the link, not a URL of its own.
	text = magnetPattern.ReplaceAllStringFunc(text, func(m string) string {
		m, tail := splitTrailing(m)
		return RedactMagnet(m) + tail
	})
	text = quotedURLPattern.ReplaceAllStringFunc(text, func(q string) string {
		raw, err := strconv.Unquote(q)
		if err != nil {
			raw = strings.Trim(q, `"`)
		}
		return strconv.Quote(RedactURL(raw))
	})
	text = escapedURLPattern.ReplaceAllStringFunc(text, func(u string) string {
		u, tail := splitTrailing(u)
		if strings.HasSuffix(u, "…") {
			return u + tail
		}
		return strings.ReplaceAll(RedactURL(strings.ReplaceAll(u, `\/`, "/")), "/", `\/`) + tail
	})
	text = bareURLPattern.ReplaceAllStringFunc(text, func(u string) string {
		u, tail := splitTrailing(u)
		if strings.HasSuffix(u, "…") || strings.HasSuffix(u, "://") {
			return u + tail // already redacted above
		}
		return RedactURL(u) + tail
	})
	text = jsonSecretPattern.ReplaceAllString(text, `"${1}"${2}"`+Hidden+`"`)
	text = authorizationPattern.ReplaceAllStringFunc(text, func(m string) string {
		sub := authorizationPattern.FindStringSubmatch(m)
		if sub[2] != "" {
			return sub[1] + ": " + sub[2] + " " + Hidden
		}
		return sub[1] + ": " + Hidden
	})
	text = secretHeaderPattern.ReplaceAllString(text, "${1}${2}: "+Hidden)
	text = secretParamPattern.ReplaceAllString(text, "${1}${2}="+Hidden)
	text = loopbackKeyPattern.ReplaceAllString(text, "${1}${2}="+Hidden)
	text = encodedSecretParamPattern.ReplaceAllString(text, "${1}${2}${3}"+Hidden)
	text = schemeTokenPattern.ReplaceAllStringFunc(text, func(m string) string {
		sub := schemeTokenPattern.FindStringSubmatch(m)
		if !looksLikeCredential(sub[3]) {
			return m
		}
		return sub[1] + sub[2] + Hidden
	})
	return text
}

// maxRedactedText is how much of a text RedactText keeps (#278): enough for any error message,
// and it bounds the work on a whole answer body.
const maxRedactedText = 8 << 10

// truncateForRedaction cuts text to maxRedactedText bytes, on a rune boundary, and returns how
// many bytes it dropped. It ends the text before the last word when there is a space in its last
// 256 bytes, so a credential cut in two (too short to look like one) is dropped, not shown.
func truncateForRedaction(text string) (string, int) {
	if len(text) <= maxRedactedText {
		return text, 0
	}
	cut := maxRedactedText
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	if i := strings.LastIndexAny(text[:cut], " \t\r\n"); i > 0 && i >= cut-256 {
		cut = i
	}
	return text[:cut], len(text) - cut
}

// splitTrailing splits off the punctuation that ends a sentence or closes a bracket after a bare
// URL ("(see https://host/x)", "https://host/x, …"), and a backslash left by an escaped quote,
// so the redacted URL gives it back.
func splitTrailing(u string) (string, string) {
	end := len(u)
	for end > 0 && strings.ContainsRune(`.,;:!?)]}\`, rune(u[end-1])) {
		end--
	}
	return u[:end], u[end:]
}

// looksLikeCredential reports whether a word after "Bearer" or "Token" is a credential rather
// than a word: at least 16 characters of any kind, or 8 with a digit.
func looksLikeCredential(word string) bool {
	if len(word) >= 16 {
		return true
	}
	return len(word) >= 8 && strings.ContainsAny(word, "0123456789")
}

// redactedError is an error whose text went through RedactText. It keeps the whole error it came
// from: errors.Is and errors.As look through that error's chain (a sentinel wrapped next to a
// *url.Error is still found, #278), but a *url.Error they find is a copy whose URL went through
// RedactURL. It has no Unwrap on purpose: errors.As would then reach the original *url.Error.
type redactedError struct {
	msg  string
	orig error
	// hideHost: made by RedactServiceError (a *url.Error found by As gets ServiceLink).
	hideHost bool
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
		if e.hideHost {
			safe = &url.Error{Op: ue.Op, URL: ServiceLink, Err: RedactServiceErrorOf(ue.Err, ue.URL)}
		} else {
			safe = &url.Error{Op: ue.Op, URL: RedactURL(ue.URL), Err: RedactError(ue.Err)}
		}
	} else if v.Kind() == reflect.Interface {
		redact := RedactError
		if e.hideHost {
			redact = RedactServiceError
		}
		if r := redact(found); r != found {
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
//
// Caveat for errors.As: only a *url.Error is replaced by a redacted copy. Any other error type
// found in the chain is handed over as it is when the target has that concrete type (a
// *MyError target gets the original *MyError, whose fields or text may still hold a link). With
// an interface target, such an error is replaced by its RedactError only when that satisfies
// the interface (an `error` target does); otherwise, for example with
// interface{ Timeout() bool }, the original is handed over too. Callers that reach an error
// through errors.As must redact what they show from it themselves.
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
