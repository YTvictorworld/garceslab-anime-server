package settings

import (
	"sync"
	"testing"
)

type sample struct {
	A, B int
}

func TestNewStoreIsEmpty(t *testing.T) {
	if got := NewStore[sample]().Get(); got != nil {
		t.Fatalf("Get on a new store = %v, want nil", got)
	}
	var zero Store[sample]
	if got := zero.Get(); got != nil {
		t.Fatalf("Get on the zero store = %v, want nil", got)
	}
}

func TestSetThenGetReturnsTheSameValue(t *testing.T) {
	s := NewStore[sample]()
	v := &sample{A: 1, B: 1}
	s.Set(v)
	if got := s.Get(); got != v {
		t.Fatalf("Get = %p, want the value passed to Set %p", got, v)
	}
	w := &sample{A: 2, B: 2}
	s.Set(w)
	if got := s.Get(); got != w {
		t.Fatalf("Get after a second Set = %p, want %p", got, w)
	}
	if v.A != 1 {
		t.Fatal("Set changed the previous value")
	}
	s.Set(nil)
	if got := s.Get(); got != nil {
		t.Fatalf("Get after Set(nil) = %v, want nil", got)
	}
}

// Readers never see half a value, and never race with a save (run with -race).
func TestConcurrentGetAndSetSeeWholeValues(t *testing.T) {
	s := NewStore[sample]()
	s.Set(&sample{})
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				v := s.Get()
				if v == nil || v.A != v.B {
					t.Errorf("Get = %+v, want a whole value", v)
					return
				}
			}
		}()
	}
	for i := 1; i <= 2000; i++ {
		s.Set(&sample{A: i, B: i})
	}
	close(stop)
	wg.Wait()
	if got := s.Get(); got.A != 2000 {
		t.Fatalf("last value = %+v, want the last one set", got)
	}
}

func TestCompareAndSwapReplacesOnlyTheValueHeld(t *testing.T) {
	s := NewStore[sample]()
	v, w := &sample{A: 1}, &sample{A: 2}
	if s.CompareAndSwap(v, w) {
		t.Fatal("CompareAndSwap on an empty store with a non-nil old value swapped")
	}
	s.Set(v)
	if s.CompareAndSwap(&sample{A: 1}, w) {
		t.Fatal("CompareAndSwap swapped for an equal value that isn't the one held")
	}
	if !s.CompareAndSwap(v, w) || s.Get() != w {
		t.Fatalf("CompareAndSwap(held, next) didn't swap: Get = %p, want %p", s.Get(), w)
	}
	if !s.CompareAndSwap(w, nil) || s.Get() != nil {
		t.Fatal("CompareAndSwap to nil didn't empty the store")
	}
}
