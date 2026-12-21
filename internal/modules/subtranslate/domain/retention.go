package domain

import (
	"sort"
	"time"
)

// MinRetentionDays is the shortest "delete after N days without use" allowed (Adenda 2): the
// default is never.
const MinRetentionDays = 90

// RetentionPolicy says when finished translations are deleted. The zero value never deletes.
type RetentionPolicy struct {
	// Days without use after which a translation is deleted (0: never; else at least 90).
	Days int
	// MaxBytes caps the space of the translations (0: no cap); over it, the least recently
	// used go first.
	MaxBytes int64
}

// Normalized applies the floor of 90 days.
func (p RetentionPolicy) Normalized() RetentionPolicy {
	if p.Days < 0 {
		p.Days = 0
	}
	if p.Days > 0 && p.Days < MinRetentionDays {
		p.Days = MinRetentionDays
	}
	if p.MaxBytes < 0 {
		p.MaxBytes = 0
	}
	return p
}

// StoredResult is a finished translation on disk.
type StoredResult struct {
	JobID      string
	Bytes      int64
	LastAccess time.Time
	// Active: a job still running, or someone is watching it; never deleted.
	Active bool
}

// ToDelete returns the jobs whose results the policy deletes now: unused for longer than the
// days, then the least recently used until the total fits the cap.
func ToDelete(items []StoredResult, p RetentionPolicy, now time.Time) []string {
	p = p.Normalized()
	var out []string
	deleted := map[string]bool{}
	var total int64
	for _, it := range items {
		total += it.Bytes
	}
	if p.Days > 0 {
		limit := now.Add(-time.Duration(p.Days) * 24 * time.Hour)
		for _, it := range items {
			if !it.Active && it.LastAccess.Before(limit) {
				out = append(out, it.JobID)
				deleted[it.JobID] = true
				total -= it.Bytes
			}
		}
	}
	if p.MaxBytes > 0 && total > p.MaxBytes {
		rest := make([]StoredResult, 0, len(items))
		for _, it := range items {
			if !deleted[it.JobID] && !it.Active {
				rest = append(rest, it)
			}
		}
		sort.SliceStable(rest, func(i, j int) bool { return rest[i].LastAccess.Before(rest[j].LastAccess) })
		for _, it := range rest {
			if total <= p.MaxBytes {
				break
			}
			out = append(out, it.JobID)
			total -= it.Bytes
		}
	}
	return out
}
