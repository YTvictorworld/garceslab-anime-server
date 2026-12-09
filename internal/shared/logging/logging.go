package logging

import (
	"net/url"
	"strings"

	"github.com/rs/zerolog"
)

// ForModule returns base with a "module" field, so every line a module writes says which one.
func ForModule(base zerolog.Logger, module string) zerolog.Logger {
	return base.With().Str("module", module).Logger()
}

// Hidden replaces a value the redactor can't show safely.
const Hidden = "<hidden>"

// RedactURL returns the part of raw that is safe to log: the scheme and the host, with "/…" when
// anything followed (path, query, fragment), e.g. "https://api.example.com/…". User names and
// passwords, paths (where some providers put an API key or a base64 configuration), queries and
// fragments are never shown. A link without a host ("magnet:?xt=…") keeps only its scheme
// ("magnet:…"); anything that isn't a URL becomes Hidden.
func RedactURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return Hidden
	}
	scheme := strings.ToLower(u.Scheme)
	if u.Host == "" {
		if u.Opaque == "" && u.Path == "" && u.RawQuery == "" && u.Fragment == "" {
			return scheme + ":"
		}
		return scheme + ":…"
	}
	out := scheme + "://" + u.Host
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		out += "/…"
	}
	return out
}
