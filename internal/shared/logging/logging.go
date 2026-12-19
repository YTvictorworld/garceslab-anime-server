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

// RedactMagnet returns the part of a magnet link that is safe to log: its info hashes
// ("magnet:?xt=urn:btih:<hash>", with "&…" when anything followed). The trackers ("tr=") of a
// private tracker's release carry the user's passkey, so they, the name and every other
// parameter are left out (#278). A magnet link without a readable info hash becomes "magnet:…";
// anything that isn't a magnet link goes through RedactURL.
func RedactMagnet(raw string) string {
	raw = strings.TrimSpace(raw)
	const prefix = "magnet:?"
	if len(raw) < len(prefix) || !strings.EqualFold(raw[:len(prefix)], prefix) {
		return RedactURL(raw)
	}
	// ParseQuery keeps the pairs it could read when another one is malformed (a ";", a stray
	// "%"): the info hash survives, and the rejected pair counts as something that followed.
	query, err := url.ParseQuery(raw[len(prefix):])
	var hashes []string
	for _, xt := range query["xt"] {
		if isInfoHashURN(xt) {
			hashes = append(hashes, xt)
		}
	}
	if len(hashes) == 0 {
		return "magnet:…"
	}
	out := prefix + "xt=" + strings.Join(hashes, "&xt=")
	if err != nil || len(query) > 1 || len(query["xt"]) != len(hashes) {
		out += "&…"
	}
	return out
}

// isInfoHashURN reports whether xt is "urn:btih:<hash>" or "urn:btmh:<hash>" with a hash of
// letters and digits only.
func isInfoHashURN(xt string) bool {
	lower := strings.ToLower(xt)
	var hash string
	switch {
	case strings.HasPrefix(lower, "urn:btih:"), strings.HasPrefix(lower, "urn:btmh:"):
		hash = xt[len("urn:btih:"):]
	default:
		return false
	}
	if hash == "" {
		return false
	}
	for _, c := range hash {
		if (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}
