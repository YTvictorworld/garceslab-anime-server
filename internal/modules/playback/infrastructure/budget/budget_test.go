package budget

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"seanime/internal/database/models"
	"seanime/internal/modules/playback/application/playbacksession"
	"seanime/internal/shared/thermal"

	"github.com/stretchr/testify/require"
)

type fakeThermo struct {
	mu       sync.Mutex
	cpu, gpu float64
	seq      uint64
}

func (f *fakeThermo) set(cpu, gpu float64) {
	f.mu.Lock()
	f.cpu, f.gpu = cpu, gpu
	f.seq++
	f.mu.Unlock()
}
func (f *fakeThermo) Read() (thermal.Reading, thermal.Reading, uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return thermal.Reading{C: f.cpu, OK: true}, thermal.Reading{C: f.gpu, OK: true}, f.seq
}

type harness struct {
	b      *Budget
	limit  atomic.Int64
	thermo *fakeThermo
	ready  atomic.Bool
	expire chan time.Time
}

func newHarness(limit int) *harness {
	h := &harness{thermo: &fakeThermo{}, expire: make(chan time.Time)}
	h.limit.Store(int64(limit))
	h.ready.Store(true)
	h.thermo.set(50, 50)
	h.b = New(Config{
		Limits:      func() Limits { return Limits{MaxConversions: int(h.limit.Load()), Heat: DefaultHeat()} },
		Thermometer: func() Thermometer { return h.thermo },
		Status: func() Status {
			if h.ready.Load() {
				return Status{Ready: true}
			}
			return Status{Reason: "no NVIDIA GPU is available to the server"}
		},
		After: func(time.Duration) <-chan time.Time { return h.expire },
	})
	return h
}

func TestLimitAndOneSlotPerSession(t *testing.T) {
	h := newHarness(2)
	ctx := context.Background()
	r1, err := h.b.Acquire(ctx, "a", false, nil)
	require.NoError(t, err)
	again, err := h.b.Acquire(ctx, "a", false, nil)
	require.NoError(t, err, "a session's tier switch keeps its slot")
	_, err = h.b.Acquire(ctx, "b", false, nil)
	require.NoError(t, err)
	_, err = h.b.Acquire(ctx, "c", false, nil)
	require.ErrorIs(t, err, playbacksession.ErrConversionBusy)
	require.Equal(t, 2, h.b.Running())
	r1()
	again() // the same slot: freed once
	require.Equal(t, 1, h.b.Running())

	// A limit changed in the settings applies to the next conversion.
	h.limit.Store(3)
	_, err = h.b.Acquire(ctx, "c", false, nil)
	require.NoError(t, err)
	_, err = h.b.Acquire(ctx, "d", false, nil)
	require.NoError(t, err)
	h.limit.Store(0)
	_, err = h.b.Acquire(ctx, "e", false, nil)
	require.ErrorIs(t, err, playbacksession.ErrConversionUnavailable)
	require.Contains(t, err.Error(), "turned off")
}

func TestUnavailableWithoutAWorkingGPU(t *testing.T) {
	h := newHarness(2)
	h.ready.Store(false)
	_, err := h.b.Acquire(context.Background(), "a", true, nil)
	require.ErrorIs(t, err, playbacksession.ErrConversionUnavailable)
	require.Contains(t, err.Error(), "no NVIDIA GPU")
}

// A start that can't play the original waits in the queue, oldest first, and gets the first
// slot freed; past the wait it gets ErrConversionBusy.
func TestQueue(t *testing.T) {
	h := newHarness(1)
	ctx := context.Background()
	release, err := h.b.Acquire(ctx, "a", false, nil)
	require.NoError(t, err)

	var aheads sync.Map
	got := make(chan string, 2)
	errs := make(chan error, 2)
	for _, id := range []string{"b", "c"} {
		go func() {
			r, err := h.b.Acquire(ctx, id, true, func(n int) { aheads.Store(id, n) })
			if err != nil {
				errs <- err
				return
			}
			got <- id
			_ = r
		}()
		require.Eventually(t, func() bool { _, ok := aheads.Load(id); return ok }, time.Second, time.Millisecond)
	}
	b, _ := aheads.Load("b")
	c, _ := aheads.Load("c")
	require.Equal(t, 0, b)
	require.Equal(t, 1, c, "one ahead")

	release()
	require.Equal(t, "b", <-got, "oldest first")
	close(h.expire) // c's wait runs out
	require.ErrorIs(t, <-errs, playbacksession.ErrConversionBusy)
}

// Queue positions go out from their own goroutines: an older one arriving after a newer one is
// dropped, and none arrives once the wait ended (granted, given up). Before, "2 ahead" could show
// after "0 ahead", or after the conversion started.
func TestQueuePositionsArriveInOrder(t *testing.T) {
	var got []int
	w := &waiter{onQueue: func(n int) { got = append(got, n) }}
	w.tell(1, 2)
	w.tell(3, 0)
	w.tell(2, 1) // late
	require.Equal(t, []int{2, 0}, got)
	w.done.Store(true)
	w.tell(4, 0)
	require.Equal(t, []int{2, 0}, got, "nothing after the wait ended")

	// Through the budget: whatever the goroutines' order, the positions told never go up, and
	// nothing is told after the slot was granted.
	for range 50 {
		h := newHarness(1)
		ctx := context.Background()
		rel, err := h.b.Acquire(ctx, "a", false, nil)
		require.NoError(t, err)
		var mu sync.Mutex
		told := map[string][]int{}
		granted := map[string]bool{}
		afterGrant := false
		ids := []string{"b", "c", "d", "e"}
		releases := make(chan func(), len(ids))
		for _, id := range ids {
			go func() {
				r, err := h.b.Acquire(ctx, id, true, func(n int) {
					mu.Lock()
					defer mu.Unlock()
					if granted[id] {
						afterGrant = true
					}
					told[id] = append(told[id], n)
				})
				if err == nil {
					mu.Lock()
					granted[id] = true
					mu.Unlock()
					releases <- r
				}
			}()
			require.Eventually(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(told[id]) > 0 }, time.Second, time.Millisecond)
		}
		rel()
		for range ids {
			(<-releases)()
		}
		time.Sleep(time.Millisecond)
		mu.Lock()
		for id, ns := range told {
			for i := 1; i < len(ns); i++ {
				require.LessOrEqual(t, ns[i], ns[i-1], "%s was told %v", id, ns)
			}
		}
		require.False(t, afterGrant, "a position arrived after the slot was granted")
		mu.Unlock()
	}
}

// No new conversion while the medians of the last three readings are at or over 85 °C (CPU) or
// 82 °C (GPU); accepted again at 75/72. Translation's limits are lower, so it pauses first.
func TestHeat(t *testing.T) {
	h := newHarness(2)
	ctx := context.Background()
	for range 3 {
		h.thermo.set(86, 60)
		h.b.CheckHeat()
	}
	_, err := h.b.Acquire(ctx, "a", false, nil)
	require.ErrorIs(t, err, playbacksession.ErrConversionHot)
	for range 3 {
		h.thermo.set(78, 60) // under 85 but not cool enough
		h.b.CheckHeat()
	}
	hot, cpu, _ := h.b.Hot()
	require.True(t, hot)
	require.Equal(t, 78.0, cpu.C)
	for range 3 {
		h.thermo.set(74, 70)
		h.b.CheckHeat()
	}
	_, err = h.b.Acquire(ctx, "a", false, nil)
	require.NoError(t, err)
	// A repeated reading (same sequence) doesn't count twice.
	h.thermo.set(90, 90)
	for range 5 {
		h.b.CheckHeat()
	}
	hot, _, _ = h.b.Hot()
	require.False(t, hot, "one reading of 90 °C is not a median")
}

func TestVideoMemoryBeforeEachProcess(t *testing.T) {
	var free atomic.Int64
	now := time.Unix(0, 0)
	var mu sync.Mutex
	b := New(Config{
		FreeMemoryMiB: func(context.Context) (int, bool) { return int(free.Load()), true },
		Now:           func() time.Time { mu.Lock(); defer mu.Unlock(); return now },
		After: func(d time.Duration) <-chan time.Time {
			mu.Lock()
			now = now.Add(d)
			mu.Unlock()
			ch := make(chan time.Time, 1)
			ch <- now
			return ch
		},
	})
	free.Store(500)
	require.NoError(t, b.BeforeProcess(context.Background()))
	free.Store(300)
	err := b.BeforeProcess(context.Background())
	require.ErrorIs(t, err, playbacksession.ErrConversionBusy, "after waiting MemoryWait")
	require.Contains(t, err.Error(), "300 MiB")

	unread := New(Config{FreeMemoryMiB: func(context.Context) (int, bool) { return 0, false }})
	require.NoError(t, unread.BeforeProcess(context.Background()), "unreadable: the ffmpeg starts")
}

// A passed check keeps MinFreeMiB aside for a few seconds: the ffmpeg hasn't allocated its video
// memory yet, so the next check doesn't count that memory as free. Before, two ffmpegs starting
// together both saw 600 MiB free and both started.
func TestVideoMemoryIsReservedForAStartingProcess(t *testing.T) {
	var free atomic.Int64
	now := time.Unix(0, 0)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	b := New(Config{
		FreeMemoryMiB: func(context.Context) (int, bool) { return int(free.Load()), true },
		Now:           clock,
		After: func(d time.Duration) <-chan time.Time {
			mu.Lock()
			now = now.Add(d)
			mu.Unlock()
			ch := make(chan time.Time, 1)
			ch <- now
			return ch
		},
	})
	free.Store(1000)
	start := clock()
	require.NoError(t, b.BeforeProcess(context.Background()))
	require.NoError(t, b.BeforeProcess(context.Background()), "1000 MiB: room for two")
	require.Equal(t, start, clock(), "neither waited")

	free.Store(600) // what nvidia-smi still says while the two ffmpegs start
	require.NoError(t, b.BeforeProcess(context.Background()))
	require.GreaterOrEqual(t, clock().Sub(start), ReserveFor, "the third waited for the reservations to end")

	free.Store(300)
	err := b.BeforeProcess(context.Background())
	require.ErrorIs(t, err, playbacksession.ErrConversionBusy)
	require.Contains(t, err.Error(), "only 300 MiB of video memory free")
}

// Checks running at the same moment are one at a time: with room for one ffmpeg, exactly one of
// several starting together passes (run with -race).
func TestConcurrentVideoMemoryChecksPassOnce(t *testing.T) {
	never := make(chan time.Time)
	b := New(Config{
		FreeMemoryMiB: func(context.Context) (int, bool) { time.Sleep(time.Millisecond); return 600, true },
		After:         func(time.Duration) <-chan time.Time { return never },
	})
	ctx, cancel := context.WithCancel(context.Background())
	var passed atomic.Int64
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if b.BeforeProcess(ctx) == nil {
				passed.Add(1)
			}
		}()
	}
	require.Eventually(t, func() bool {
		b.memMu.Lock()
		defer b.memMu.Unlock()
		return len(b.reserved) == 1
	}, time.Second, time.Millisecond)
	time.Sleep(20 * time.Millisecond) // the others have checked and wait
	cancel()
	wg.Wait()
	require.EqualValues(t, 1, passed.Load())
}

// Many sessions acquiring and releasing at once never hold more slots than the limit (run with
// -race).
func TestConcurrentAcquiresNeverPassTheLimit(t *testing.T) {
	h := newHarness(3)
	var inside, maxInside atomic.Int64
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := string(rune('A' + i))
			r, err := h.b.Acquire(context.Background(), id, false, nil)
			if err != nil {
				if !errors.Is(err, playbacksession.ErrConversionBusy) {
					t.Error(err)
				}
				return
			}
			n := inside.Add(1)
			for {
				m := maxInside.Load()
				if n <= m || maxInside.CompareAndSwap(m, n) {
					break
				}
			}
			time.Sleep(time.Millisecond)
			inside.Add(-1)
			r()
		}()
	}
	wg.Wait()
	require.LessOrEqual(t, maxInside.Load(), int64(3))
	require.Zero(t, h.b.Running())
}

func TestSettings(t *testing.T) {
	i := func(v int) *int { return &v }
	require.Equal(t, Limits{MaxConversions: 2, Heat: DefaultHeat()}, LimitsFrom(nil))
	l := LimitsFrom(&models.MediastreamSettings{MaxSimultaneousConversions: i(0), ConversionCPUPause: i(90)})
	require.Equal(t, 0, l.MaxConversions, "0 turns conversion off")
	require.Equal(t, 90.0, l.Heat.CPUPause)
	require.Equal(t, 82.0, l.Heat.GPUPause)

	require.NoError(t, ValidateSettings(&models.MediastreamSettings{}))
	require.NoError(t, ValidateSettings(&models.MediastreamSettings{MaxSimultaneousConversions: i(4)}))
	require.Error(t, ValidateSettings(&models.MediastreamSettings{MaxSimultaneousConversions: i(-1)}))
	require.Error(t, ValidateSettings(&models.MediastreamSettings{MaxSimultaneousConversions: i(33)}))
	require.Error(t, ValidateSettings(&models.MediastreamSettings{ConversionGPUPause: i(30)}))
	require.Error(t, ValidateSettings(&models.MediastreamSettings{ConversionCPUResume: i(85)}), "resume must be under pause")
}
