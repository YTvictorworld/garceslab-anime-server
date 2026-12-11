package archtest

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// parseAllowlist reads legacy_allowlist.txt: one "<rule> <where> <what>" per line, sorted,
// without duplicates; "#" starts a comment. It returns the entries with their line numbers.
//
// New code can't be listed: an entry for internal/modules, internal/shared, internal/host or
// internal/parked is an error, because those folders are born following the rules.
func parseAllowlist(text string) (map[string]int, []error) {
	entries := map[string]int{}
	var errs []error
	prev := ""
	for i, raw := range strings.Split(text, "\n") {
		n := i + 1
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 3 {
			errs = append(errs, fmt.Errorf("line %d: want \"<rule> <where> <what>\", got %q", n, line))
			continue
		}
		if !contains(allRules, fields[0]) {
			errs = append(errs, fmt.Errorf("line %d: unknown rule %q (known: %s)", n, fields[0], strings.Join(allRules, ", ")))
		}
		for _, newCode := range []string{"internal/modules", "internal/shared", "internal/host", "internal/parked"} {
			if fields[1] == newCode || strings.HasPrefix(fields[1], newCode+"/") {
				errs = append(errs, fmt.Errorf("line %d: %s is new code: it follows the rules, it can't be an exception", n, fields[1]))
			}
		}
		key := strings.Join(fields, " ")
		if first, dup := entries[key]; dup {
			errs = append(errs, fmt.Errorf("line %d: duplicate of line %d", n, first))
			continue
		}
		if prev != "" && key < prev {
			errs = append(errs, fmt.Errorf("line %d: not sorted (%q comes after %q); keep the list sorted (LC_ALL=C sort)", n, key, prev))
		}
		prev = key
		entries[key] = n
	}
	return entries, errs
}

// applyAllowlist splits violations into the ones not listed (they fail the test) and returns the
// listed entries that no longer match anything (stale: they must be deleted, so the list shrinks).
func applyAllowlist(violations []violation, allow map[string]int) (unexpected []violation, stale []string) {
	used := map[string]bool{}
	for _, v := range violations {
		if _, ok := allow[v.key()]; ok {
			used[v.key()] = true
			continue
		}
		unexpected = append(unexpected, v)
	}
	for key, line := range allow {
		if !used[key] {
			stale = append(stale, fmt.Sprintf("%s (line %d)", key, line))
		}
	}
	sort.Strings(stale)
	return unexpected, stale
}

var (
	tableName = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)
	ownerName = regexp.MustCompile(`^(parked/)?[a-z][a-z0-9]*$`)
)

// parseTableOwners reads table_owners.txt: one "<database file> <table> <owner>" per line. The
// owner is a module name (internal/modules/<owner>) or parked/<feature>. A table name may have
// more than one owner only in different database files.
func parseTableOwners(text string) (map[string][]string, []error) {
	owners := map[string][]string{}
	seen := map[string]int{}
	var errs []error
	for i, raw := range strings.Split(text, "\n") {
		n := i + 1
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 3 {
			errs = append(errs, fmt.Errorf("line %d: want \"<database> <table> <owner>\", got %q", n, line))
			continue
		}
		db, table, owner := fields[0], fields[1], fields[2]
		if !strings.HasSuffix(db, ".db") {
			errs = append(errs, fmt.Errorf("line %d: database %q should be a file name ending in .db", n, db))
		}
		if !tableName.MatchString(table) {
			errs = append(errs, fmt.Errorf("line %d: bad table name %q", n, table))
		}
		if !ownerName.MatchString(owner) {
			errs = append(errs, fmt.Errorf("line %d: bad owner %q (a module name or parked/<feature>)", n, owner))
		}
		if first, dup := seen[db+" "+table]; dup {
			errs = append(errs, fmt.Errorf("line %d: table %s of %s already has an owner (line %d)", n, table, db, first))
			continue
		}
		seen[db+" "+table] = n
		if !contains(owners[table], owner) {
			owners[table] = append(owners[table], owner)
		}
	}
	return owners, errs
}
