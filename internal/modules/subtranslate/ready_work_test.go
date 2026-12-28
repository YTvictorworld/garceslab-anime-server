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
	w := newReadyWork(parent)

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
