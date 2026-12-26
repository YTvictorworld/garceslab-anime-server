package domain

import "testing"

func TestKeysAreStableAndSeparateVariants(t *testing.T) {
	f := FileRef{Provider: "TorBox", InfoHash: "ABC", FileID: "3", FilePath: "show/ep1.mkv"}
	g := FileRef{Provider: "torbox", InfoHash: "abc", FileID: "3", FilePath: "show/ep1.mkv"}
	if f.Key() != g.Key() {
		t.Fatal("provider and hash case must not matter")
	}
	a := ResultKey(f.Key(), 77, 3, "es-419", "equilibrado", 1)
	if a != ResultKey(f.Key(), 77, 3, "ES-419", "equilibrado", 1) {
		t.Fatal("target case must not matter")
	}
	for _, other := range []string{
		ResultKey(f.Key(), 77, 3, "es-ES", "equilibrado", 1),
		ResultKey(f.Key(), 77, 3, "es-419", "calidad", 1),
		ResultKey(f.Key(), 77, 3, "es-419", "equilibrado", 2),
		ResultKey(f.Key(), 78, 3, "es-419", "equilibrado", 1),
		ResultKey(f.Key(), 0, 3, "es-419", "equilibrado", 1),
	} {
		if other == a {
			t.Fatal("variant, preset, prompt version and source track are part of the key")
		}
	}
}

func TestJobPriorityAndRank(t *testing.T) {
	if JobPriority(true, false, nil) != PriorityWatching {
		t.Fatal("watching wins")
	}
	if JobPriority(false, true, []Reason{ReasonPrefetch}) != PriorityFinish {
		t.Fatal("a started job nobody watches is finished in the background")
	}
	if JobPriority(false, false, []Reason{ReasonPrefetch, ReasonManual}) != PriorityManual {
		t.Fatal("the best reason counts")
	}
	if JobPriority(false, false, []Reason{ReasonPrefetch}) != PriorityPrefetch {
		t.Fatal("prefetch last")
	}
	order := []int{
		Rank(PriorityWatching, NeedUrgent), Rank(PriorityWatching, NeedAhead), Rank(PriorityWatching, NeedBuffer),
		Rank(PriorityWatching, NeedGaps), Rank(PriorityFinish, NeedRest), Rank(PriorityManual, NeedRest), Rank(PriorityPrefetch, NeedRest),
	}
	for i := 1; i < len(order); i++ {
		if order[i] <= order[i-1] {
			t.Fatalf("rank order broken at %d: %v", i, order)
		}
	}
}

func TestProgressAndWarning(t *testing.T) {
	if Progress(30, 100) != 30 || Progress(0, 0) != 100 || Progress(5, 4) != 100 {
		t.Fatal("progress")
	}
	if !FallbackWarning(11, 100) || FallbackWarning(10, 100) {
		t.Fatal("more than 10 % in the source language is a warning")
	}
	if TrackTitle("es-ES") == TrackTitle("es-419") {
		t.Fatal("labels per variant")
	}
}
