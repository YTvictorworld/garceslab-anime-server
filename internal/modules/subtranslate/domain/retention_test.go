package domain

import (
	"testing"
	"time"
)

func TestRetention(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	items := []StoredResult{
		{JobID: "old", Bytes: 100, LastAccess: now.Add(-200 * day)},
		{JobID: "mid", Bytes: 100, LastAccess: now.Add(-60 * day)},
		{JobID: "new", Bytes: 100, LastAccess: now.Add(-1 * day)},
		{JobID: "busy", Bytes: 100, LastAccess: now.Add(-400 * day), Active: true},
	}
	if got := ToDelete(items, RetentionPolicy{}, now); len(got) != 0 {
		t.Fatalf("never by default: %v", got)
	}
	if got := ToDelete(items, RetentionPolicy{Days: 30}, now); len(got) != 1 || got[0] != "old" {
		t.Fatalf("30 days means at least 90: %v", got)
	}
	if got := ToDelete(items, RetentionPolicy{MaxBytes: 250}, now); len(got) != 2 || got[0] != "old" || got[1] != "mid" {
		t.Fatalf("least used first until it fits, active kept: %v", got)
	}
}

func TestNextAiringCheck(t *testing.T) {
	air := time.Date(2026, 12, 22, 15, 30, 0, 0, time.UTC)
	if n, exp := NextAiringCheck(air, air.Add(-48*time.Hour)); exp || !n.Equal(air.Add(30*time.Minute)) {
		t.Fatal("before airing: 30 min after the airing time")
	}
	cases := []struct {
		since, step time.Duration
	}{{time.Hour, time.Hour}, {20 * time.Hour, 2 * time.Hour}, {3 * 24 * time.Hour, 12 * time.Hour}}
	for _, c := range cases {
		now := air.Add(c.since)
		if n, exp := NextAiringCheck(air, now); exp || n.Sub(now) != c.step {
			t.Fatalf("since %v: next in %v, want %v", c.since, n.Sub(now), c.step)
		}
	}
	if _, exp := NextAiringCheck(air, air.Add(7*24*time.Hour)); !exp {
		t.Fatal("expires after 7 days")
	}
	if n, _ := NextAiringCheck(air, air.Add(7*24*time.Hour-time.Hour)); !n.Equal(air.Add(7 * 24 * time.Hour)) {
		t.Fatal("the last check is at 7 days")
	}
}

func TestInNightWindow(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2026, 1, 1, h, 0, 0, 0, time.UTC) }
	if !InNightWindow(at(3), 2, 8) || InNightWindow(at(9), 2, 8) || !InNightWindow(at(23), 22, 6) || !InNightWindow(at(12), 0, 0) {
		t.Fatal("night window")
	}
}
