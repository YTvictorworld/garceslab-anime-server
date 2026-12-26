package translate

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"seanime/internal/modules/subtranslate/domain/lang"
	"seanime/internal/modules/subtranslate/domain/markers"
)

// Issue codes of the line validation (blocking: a line with any of them is retried,
// then falls back to the source).
const (
	IssueMissing      = "missing"      // the reply has no item for this id
	IssueEmpty        = "empty"        // empty translation
	IssueTags         = "tags"         // placeholders lost, duplicated, invented or reordered
	IssueBreaks       = "breaks"       // more ⟦N⟧ than allowed
	IssueLanguage     = "language"     // still in the source language
	IssueUntranslated = "untranslated" // identical to the source
	IssueLength       = "length"       // outside 0.5–2.2× the source length
	IssueNumbers      = "numbers"      // a number of the source is missing
	IssueNote         = "note"         // translator note or explanation
	IssueContext      = "context"      // copied a context line
	IssueRepeat       = "repeat"       // same text for several different lines (loop)
	IssueGlossary     = "glossary"     // a glossary name of the source is missing
	IssueFormat       = "format"       // leftovers of the reply's JSON format ("],[85,") in the text
)

func numberRe() *regexp.Regexp { return regexp.MustCompile(`\d+`) }
func noteRe() *regexp.Regexp {
	return regexp.MustCompile(`(?i)(\bnote\s*:|\(tl|\btl\s*:|\btranslator|\bn\.?\s?d\.?\s?t\b|\btraducci[oó]n\s*:)`)
}

// formatDebrisRe matches pieces of the batch reply's format ({"id":…,"t":[[id,"text"],…]}) that
// never belong in a subtitle. Every piece needs the item's numeric id or one of the reply's keys
// followed by its value, so bracket styles of real subtitles ("[Risas], [Aplausos]",
// `[Cartel: "Cerrado"]`) are not taken for it: an item separator with the next id "],[85,", the
// start of an item "[85," at the end or before a quote, or a key `"t":[`.
func formatDebrisRe() *regexp.Regexp {
	return regexp.MustCompile(`\]\s*,\s*\[\s*-?\d+\s*,|\[\s*-?\d+\s*,\s*("|$)|"(id|t|g)"\s*:\s*["\[]`)
}

// HasFormatDebris reports whether a translation carries leftovers of the batch reply's format:
// the model ran two items together (a missing closing quote) and the next item's start ended up
// inside the text.
func HasFormatDebris(s string) bool { return formatDebrisRe().MatchString(s) }

// CheckLine runs the per-line checks. ctx holds the normalized plain context lines of the
// batch (Normalize); names are the glossary's personal names and fixed terms: one that is in
// the source must be in the translation.
func CheckLine(det *lang.Detector, src markers.Masked, out string, ctx map[string]bool, names []GlossaryEntry) []string {
	var issues []string
	plainOut := markers.Plain(out)
	plainSrc := markers.Plain(src.Text)
	if strings.TrimSpace(plainOut) == "" && strings.TrimSpace(plainSrc) != "" {
		return []string{IssueEmpty}
	}
	p := src.Check(out)
	if len(p.Missing) > 0 || len(p.Duplicated) > 0 || len(p.Invented) > 0 || p.OutOfOrder {
		issues = append(issues, IssueTags)
	}
	if p.TooManyBreaks {
		issues = append(issues, IssueBreaks)
	}
	if det.Detect(plainOut) == lang.Source {
		issues = append(issues, IssueLanguage)
	} else if strings.EqualFold(normalize(plainOut), normalize(plainSrc)) && len(lang.Words(plainSrc)) > 3 {
		// Short identical lines are fine: names, "OK", "Huh?".
		issues = append(issues, IssueUntranslated)
	}
	if ns, no := utf8.RuneCountInString(plainSrc), utf8.RuneCountInString(plainOut); ns >= 12 {
		r := float64(no) / float64(ns)
		if r < 0.5 || r > 2.2 {
			issues = append(issues, IssueLength)
		}
	}
	for _, n := range numberRe().FindAllString(plainSrc, -1) {
		if !strings.Contains(plainOut, n) {
			issues = append(issues, IssueNumbers)
			break
		}
	}
	if HasFormatDebris(plainOut) && !HasFormatDebris(plainSrc) {
		issues = append(issues, IssueFormat)
	}
	if noteRe().MatchString(plainOut) && !noteRe().MatchString(plainSrc) {
		issues = append(issues, IssueNote)
	}
	for _, g := range names {
		if g.Source == "" || g.Target == "" {
			continue
		}
		if containsWord(plainSrc, g.Source) && !containsWord(plainOut, g.Target) {
			issues = append(issues, IssueGlossary)
			break
		}
	}
	if ctx[normalize(plainOut)] && !strings.EqualFold(normalize(plainOut), normalize(plainSrc)) && len(lang.Words(plainOut)) > 2 {
		issues = append(issues, IssueContext)
	}
	return issues
}

func normalize(s string) string {
	return strings.Join(lang.Words(s), " ")
}

// Normalize is the comparable form of a plain line: lowercase words joined by one space.
func Normalize(s string) string { return normalize(s) }

// containsWord reports whether phrase appears in s as whole words (case-insensitive).
func containsWord(s, phrase string) bool {
	hay := " " + normalize(s) + " "
	needle := normalize(phrase)
	return needle != "" && strings.Contains(hay, " "+needle+" ")
}

// TagsBroken is true when the output does not keep the tags of the source exactly
// (the "broken tags" metric).
func TagsBroken(src markers.Masked, out string) bool {
	p := src.Check(out)
	return len(p.Missing) > 0 || len(p.Duplicated) > 0 || len(p.Invented) > 0 || p.OutOfOrder || p.TooManyBreaks
}
