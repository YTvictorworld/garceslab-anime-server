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
	// clientServicePattern is a debrid service's name, alone ("torbox: Failed to get torrent") or
	// inside a host name.
	clientServicePattern = `(?i)[a-z0-9.\-]*(?:torbox|tb-cdn|real-?debrid|all-?debrid|premiumize|debrid-?link)[a-z0-9.\-]*`
)

// ClientText returns text without any link and with every debrid service name replaced by
// "debrid service": "torbox: Failed to get torrent: Get \"https://api.torbox.app/…\": EOF"
// becomes "debrid service: Failed to get torrent: Get \"(link)\": EOF".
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
	return regexp.MustCompile(clientServicePattern).ReplaceAllString(text, "debrid service")
}
