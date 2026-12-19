package domain

import (
	"regexp"
	"strings"
)

// What a client (the TV, the web, a plugin) may read about a stream start: the owner wants
// clients never to learn which debrid service the server uses. Server logs may name it.

const (
	// clientLinkPattern is a URL, up to the first space or quote: its host names the service
	// (api.torbox.app, its CDN), so a client gets none of it.
	clientLinkPattern = `\b[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]*`
	// clientTokenPattern is a run of name characters: a word, a dotted name, a host or a path.
	clientTokenPattern = `[A-Za-z0-9._\-/]+`
	// clientServiceName is a debrid service's name as a whole word ("torbox: Failed to get
	// torrent", "Real-Debrid is down").
	clientServiceName = `(?i)^(?:torbox|real-?debrid|all-?debrid|premiumize|debrid-?link)$`
	// clientSpacedName is a service's name written in two words ("Real Debrid", "All Debrid"),
	// not inside a dotted name or a path.
	clientSpacedName = `(?i)(^|[^A-Za-z0-9._/\-])(?:real|all)\s+debrid([^A-Za-z0-9._/\-]|$)`
	// clientServiceHost is a host of a debrid service (its API or its CDN).
	clientServiceHost = `(?i)^(?:[a-z0-9\-]+\.)*(?:torbox\.app|tb-cdn\.[a-z]+|real-debrid\.com|alldebrid\.(?:com|fr)|premiumize\.me|debrid-link\.(?:com|fr))$`
)

// ClientText returns text without any link and with every debrid service name or host replaced
// by "debrid service": "torbox: Failed to get torrent: Get \"https://api.torbox.app/…\": EOF"
// becomes "debrid service: Failed to get torrent: Get \"(link)\": EOF". Only whole words and
// hosts are replaced: a release named "Show.TorBox.Edition" or a path such as
// "/data/torbox-cache/" stays as it is.
func ClientText(text string) string {
	if text == "" {
		return text
	}
	// Compiled per call (a module keeps no package-level state); it runs a few times per start.
	text = regexp.MustCompile(clientLinkPattern).ReplaceAllStringFunc(text, func(link string) string {
		// punctuation right after a link ends the sentence, not the link
		trimmed := strings.TrimRight(link, ".,:;!?)")
		return "(link)" + link[len(trimmed):]
	})
	text = regexp.MustCompile(clientSpacedName).ReplaceAllString(text, "${1}debrid service${2}")
	name := regexp.MustCompile(clientServiceName)
	host := regexp.MustCompile(clientServiceHost)
	return regexp.MustCompile(clientTokenPattern).ReplaceAllStringFunc(text, func(token string) string {
		// a full stop or a hyphen at the end belongs to the sentence ("…said TorBox.")
		core := strings.TrimRight(token, ".-")
		if name.MatchString(core) || host.MatchString(core) {
			return "debrid service" + token[len(core):]
		}
		// a service's host with a path but no scheme ("api.torbox.app/v1/api/torrents")
		if h, _, found := strings.Cut(core, "/"); found && host.MatchString(h) {
			return "debrid service"
		}
		return token
	})
}
