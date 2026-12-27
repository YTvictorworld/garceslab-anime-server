package logging

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// A debrid service's links and hosts name the service (api.torbox.app, api.real-debrid.com, its
// CDN), and the owner's logs and the clients must never learn which service the server uses
// (#100). RedactURL keeps the scheme and host, which is right for other links; the Service
// variants hide the host too: every URL becomes ServiceLink, and every host one of those URLs
// named becomes ServiceHost wherever else it appears in the text (Go's network errors repeat it:
// `dial tcp: lookup api.real-debrid.com: no such host`).

const (
	// ServiceLink replaces a debrid or stream link.
	ServiceLink = "debrid://…"
	// ServiceHost replaces a debrid service's host name outside a link.
	ServiceHost = "debrid-host"
)

var (
	// An IPv4 address (a CDN's, in "dial tcp 203.0.113.7:443: connect: connection refused").
	ipv4Pattern = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	// An IPv6 address as Go writes it with a port ("[2001:db8::1]:443").
	ipv6Pattern = regexp.MustCompile(`\[[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*\]`)
)

// hideIPs replaces every IP address but the loopback ones (the server's own loopback source)
// with ServiceHost: a CDN's address points at the service as surely as its name.
func hideIPs(text string) string {
	var b strings.Builder
	last := 0
	for _, loc := range ipv4Pattern.FindAllStringIndex(text, -1) {
		m := text[loc[0]:loc[1]]
		// Part of a longer dotted number (a version "1.2.3.4.5"): not an address.
		longer := (loc[0] > 0 && text[loc[0]-1] == '.') || (loc[1]+1 < len(text) && text[loc[1]] == '.' && text[loc[1]+1] >= '0' && text[loc[1]+1] <= '9')
		if ip := net.ParseIP(m); ip == nil || ip.IsLoopback() || longer {
			continue
		}
		b.WriteString(text[last:loc[0]])
		b.WriteString(ServiceHost)
		last = loc[1]
	}
	b.WriteString(text[last:])
	text = b.String()
	return ipv6Pattern.ReplaceAllStringFunc(text, func(m string) string {
		if ip := net.ParseIP(m[1 : len(m)-1]); ip == nil || ip.IsLoopback() {
			return m
		}
		return "[" + ServiceHost + "]"
	})
}

// RedactServiceURL returns ServiceLink for any link ("" stays "").
func RedactServiceURL(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	return ServiceLink
}

// RedactServiceText is RedactText that also hides the hosts: every URL becomes ServiceLink and
// the hosts they named become ServiceHost everywhere in the text.
func RedactServiceText(text string) string {
	if text == "" {
		return text
	}
	text, dropped := truncateForRedaction(text)
	text = redactServiceText(text, nil)
	if dropped > 0 {
		text += fmt.Sprintf(" …[truncated %d bytes]", dropped)
	}
	return text
}

// redactServiceText hides every URL and every host of hosts or of a URL in text, then the
// secrets outside URLs (redactText).
func redactServiceText(text string, hosts map[string]bool) string {
	if hosts == nil {
		hosts = map[string]bool{}
	}
	// Magnet links first: their trackers are part of the link (RedactMagnet keeps the hash).
	text = magnetPattern.ReplaceAllStringFunc(text, func(m string) string {
		m, tail := splitTrailing(m)
		return RedactMagnet(m) + tail
	})
	addHost := func(raw string) {
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			hosts[u.Hostname()] = true
		}
	}
	text = quotedURLPattern.ReplaceAllStringFunc(text, func(q string) string {
		raw, err := strconv.Unquote(q)
		if err != nil {
			raw = strings.Trim(q, `"`)
		}
		addHost(raw)
		return strconv.Quote(ServiceLink)
	})
	text = escapedURLPattern.ReplaceAllStringFunc(text, func(u string) string {
		u, tail := splitTrailing(u)
		if u == ServiceLink {
			return u + tail
		}
		addHost(strings.ReplaceAll(u, `\/`, "/"))
		return ServiceLink + tail
	})
	text = bareURLPattern.ReplaceAllStringFunc(text, func(u string) string {
		u, tail := splitTrailing(u)
		if u == ServiceLink {
			return u + tail
		}
		addHost(u)
		return ServiceLink + tail
	})
	// Longest first: "cdn.api.example" before "api.example".
	names := make([]string, 0, len(hosts))
	for h := range hosts {
		names = append(names, h)
	}
	sort.Slice(names, func(i, j int) bool { return len(names[i]) > len(names[j]) })
	for _, h := range names {
		text = strings.ReplaceAll(text, h, ServiceHost)
	}
	return redactText(hideIPs(text))
}

// RedactServiceError is RedactError that also hides the hosts (RedactServiceText; the hosts of
// every *url.Error in the chain too). errors.Is and errors.As still see the whole chain; a
// *url.Error errors.As finds has its URL replaced by ServiceLink.
func RedactServiceError(err error) error {
	return RedactServiceErrorOf(err)
}

// RedactServiceErrorOf is RedactServiceError that also hides the hosts of links: for an error
// that came from a request to them but doesn't hold them (the inner error of a *url.Error:
// `dial tcp: lookup api.real-debrid.com: no such host`).
func RedactServiceErrorOf(err error, links ...string) error {
	if err == nil {
		return nil
	}
	if re, ok := err.(*redactedError); ok && re.hideHost && len(links) == 0 {
		return err
	}
	hosts := map[string]bool{}
	for _, l := range links {
		if u, perr := url.Parse(l); perr == nil && u.Hostname() != "" {
			hosts[u.Hostname()] = true
		}
	}
	for _, ue := range collectURLErrors(err, nil) {
		if u, perr := url.Parse(ue.URL); perr == nil && u.Hostname() != "" {
			hosts[u.Hostname()] = true
		}
	}
	msg := err.Error()
	text, dropped := truncateForRedaction(msg)
	text = redactServiceText(text, hosts)
	if dropped > 0 {
		text += fmt.Sprintf(" …[truncated %d bytes]", dropped)
	}
	orig := err
	if re, ok := err.(*redactedError); ok {
		orig = re.orig
	}
	return &redactedError{msg: text, orig: orig, hideHost: true}
}
