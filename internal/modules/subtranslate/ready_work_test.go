package subtranslate

import (
	"context"
	"testing"
)

// Garceslab Anime (#385 review): a device's newer stream cancels the "stream ready" work of its
// previous one, so a slow answer for the previous file can't make the device watch it again.
func TestANewerStreamOfTheDeviceCancelsTheOlderReadyWork(t *testing.T) {
	parent, stop := context.WithCancel(context.Background())
	defer stop()
	w := newReadyTracker(parent)

	ep3, done3 := w.begin("web")
	ep4, done4 := w.begin("web")
	if ep3.Err() == nil {
		t.Fatal("episode 3's work goes on after episode 4 started")
	}
	if ep4.Err() != nil {
		t.Fatal("episode 4's work was cancelled")
	}
	// Episode 3's work ending late doesn't forget episode 4's.
	done3()
	tv, doneTV := w.begin("tv")
	if ep4.Err() != nil || tv.Err() != nil {
		t.Fatal("another device's stream cancels nothing of this one")
	}
	ep5, done5 := w.begin("web")
	if ep4.Err() == nil {
		t.Fatal("episode 4's work goes on after episode 5 started")
	}
	done4()
	done5()
	doneTV()
	if ep5.Err() == nil || tv.Err() == nil {
		t.Fatal("finished work keeps its context")
	}
	w.mu.Lock()
	n := len(w.running)
	w.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d finished works still recorded", n)
	}

	// Requests without a device never cancel each other; the module's stop cancels everything.
	a, doneA := w.begin("")
	b, doneB := w.begin("")
	defer doneA()
	defer doneB()
	if a.Err() != nil || b.Err() != nil {
		t.Fatal("requests without a device cancelled each other")
	}
	stop()
	if a.Err() == nil {
		t.Fatal("the module's stop doesn't end the work")
	}
}

// The device leaving the player cancels its running work too (the stream-stopped event, handled
// before StopWatching in the same loop).
func TestLeavingThePlayerCancelsTheReadyWork(t *testing.T) {
	w := newReadyTracker(context.Background())
	ctx, done := w.begin("web")
	other, doneOther := w.begin("tv")
	defer doneOther()
	w.cancel("web")
	if ctx.Err() == nil {
		t.Fatal("the work of a device that left the player goes on")
	}
	if other.Err() != nil {
		t.Fatal("another device's work was cancelled")
	}
	done() // ending late is harmless
	w.cancel("web")
	w.cancel("")
	next, doneNext := w.begin("web")
	defer doneNext()
	if next.Err() != nil {
		t.Fatal("a new stream after leaving starts cancelled")
	}
}
