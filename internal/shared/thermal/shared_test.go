package thermal

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type countingSensors struct {
	cpu, gpu atomic.Int64
	gpuErr   bool
}

func (c *countingSensors) CPU() (float64, error) { c.cpu.Add(1); return 61.5, nil }
func (c *countingSensors) GPU() (float64, error) {
	c.gpu.Add(1)
	if c.gpuErr {
		return 0, errors.New("no")
	}
	return 70, nil
}

// The sensors are read once per interval, however many guards ask, from any goroutine.
func TestSharedReadsOncePerInterval(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	sensors := &countingSensors{}
	s := NewShared(sensors, 5*time.Second, clock)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cpu, gpu, seq := s.Read()
			if !cpu.OK || cpu.C != 61.5 || !gpu.OK || gpu.C != 70 || seq != 1 {
				t.Errorf("read %v %v %d", cpu, gpu, seq)
			}
		}()
	}
	wg.Wait()
	if sensors.cpu.Load() != 1 || sensors.gpu.Load() != 1 {
		t.Fatalf("sensors read %d/%d times", sensors.cpu.Load(), sensors.gpu.Load())
	}
	mu.Lock()
	now = now.Add(5 * time.Second)
	mu.Unlock()
	if _, _, seq := s.Read(); seq != 2 {
		t.Fatalf("seq %d after the interval", seq)
	}
	if c, err := s.CPU(); err != nil || c != 61.5 {
		t.Fatal(c, err)
	}
	sensors.gpuErr = true
	mu.Lock()
	now = now.Add(5 * time.Second)
	mu.Unlock()
	if _, err := s.GPU(); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
}
