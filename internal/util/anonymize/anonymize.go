// Package anonymize hides private data in log files before the server sends them to the web's
// log viewer: the user name, home folder names, secrets in URLs, and the sensitive values of the
// settings and the debrid settings. It used to live in internal/report (Seanime's issue
// recorder), which is parked; the log viewer still needs it.
package anonymize

import (
	"bytes"
	"regexp"
	"seanime/internal/database/models"

	"github.com/samber/lo"
)

// Options is what to hide and where.
type Options struct {
	Content        []byte
	Settings       *models.Settings
	DebridSettings *models.DebridSettings
	Username       string
}

// Anonymize returns Content with every private value replaced by "[REDACTED]".
func Anonymize(opts Options) string {
	userPathPattern := regexp.MustCompile(`(?i)(/home/|/Users/|C:\\Users\\)([^/\\]+)`)

	urlSensitivePattern := regexp.MustCompile(`(?i)(\b(?:client_id|token|secret|password)=)([^&\s"']+)`)

	var toRedact []string
	if opts.Settings != nil {
		toRedact = opts.Settings.GetSensitiveValues()
	}
	if opts.DebridSettings != nil {
		toRedact = append(toRedact, opts.DebridSettings.GetSensitiveValues()...)
	}

	// Remove empty strings to avoid infinite replacements
	// don't redact "seanime"
	toRedact = lo.Filter(toRedact, func(s string, _ int) bool {
		return s != "" && s != "seanime" && s != "Seanime"
	})

	content := opts.Content

	if opts.Username != "" {
		content = bytes.ReplaceAll(content, []byte(opts.Username), []byte("[REDACTED]"))
	}
	content = userPathPattern.ReplaceAll(content, []byte("${1}[REDACTED]"))
	content = urlSensitivePattern.ReplaceAll(content, []byte("${1}[REDACTED]"))

	replacement := []byte("[REDACTED]")
	for _, redact := range toRedact {
		content = bytes.ReplaceAll(content, []byte(redact), replacement)
	}

	return string(content)
}
