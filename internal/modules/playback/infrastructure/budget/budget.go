// Package budget is the playback sessions' conversion budget (plan #100 §4.4): a conversion
// starts only when the owner's limit of simultaneous conversions, the heat and the GPU's
// self-check all allow it, and each ffmpeg that uses the GPU starts only with at least 400 MiB
// of video memory free. The GPU and its memory are shared with subtitle translation, which keeps
// its own, lower heat limits, so the person watching keeps priority.
package budget

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"seanime/internal/modules/playback/application/playbacksession"
	"seanime/internal/shared/thermal"

	"github.com/rs/zerolog"
)

// Defaults of the conversion settings.
const (
	DefaultMaxConversions = playbacksession.DefaultMaxConversions
	// MinFreeMiB is the video memory each new GPU ffmpeg needs free: about 290 MiB measured per
	// conversion, plus margin.
	MinFreeMiB = 400
	// MaxQueueWait is how long a start that can't play the original waits for a slot.
	MaxQueueWait = 60 * time.Second
	// MemoryWait is how long a new ffmpeg waits for video memory (at most two segments of the
	// old tier during a switch, plan §4.2).
	MemoryWait = 8 * time.Second
	// ReserveFor is how long a passed video-memory check keeps MinFreeMiB set aside: an ffmpeg
	// takes a moment to allocate its video memory, so two starting together would otherwise both
	// see the same free memory and both start.
	ReserveFor = 5 * time.Second
	// HeatEvery is how often the temperatures are read.
	HeatEvery = 5 * time.Second
)

// DefaultHeat are the conversion's heat limits: no new conversion at a CPU of 85 °C or a GPU of
// 82 °C, accepted again at 75/72. Translation pauses earlier (82/80).
func DefaultHeat() thermal.Limits {
	return thermal.Limits{CPUPause: playbacksession.DefaultCPUPause, GPUPause: playbacksession.DefaultGPUPause,
		CPUResume: playbacksession.DefaultCPUResume, GPUResume: playbacksession.DefaultGPUResume}
}

// Limits are the settings the budget reads for each new conversion.
type Limits struct {
	MaxConversions int
	Heat           thermal.Limits
}

// Thermometer is the server's shared temperature reader.
type Thermometer interface {
	Read() (cpu, gpu thermal.Reading, seq uint64)
}

// Config are the budget's parts.
type Config struct {
	// Limits returns the current settings (read for every new conversion: a change applies to
	// the next one without a restart).
	Limits func() Limits
	// Thermometer returns the shared reader (nil: no heat check).
	Thermometer func() Thermometer
	// FreeMemoryMiB reads the GPU's free video memory (ok false: it can't be read; nil: no check).
	FreeMemoryMiB func(ctx context.Context) (int, bool)
	// Status is the self-check's last result.
	Status func() Status
	Logger *zerolog.Logger
	// Now and After are the clock (nil: the real one); MaxWait and MemoryWait override the waits.
	Now        func() time.Time
	After      func(time.Duration) <-chan time.Time
	MaxWait    time.Duration
	MemoryWait time.Duration
}

// Budget implements playbacksession.ConversionBudget.
type Budget struct {
	cfg Config

	mu     sync.Mutex
	held   map[string]bool // session id → holds a slot
	queue  []*waiter
	guard  thermal.Guard
	hot    bool
	seq    uint64
	cpu    thermal.Reading
	gpu    thermal.Reading
	warned bool

	// memMu runs the video-memory checks one at a time; reserved holds when each passed check's
	// reservation ends.
	memMu    sync.Mutex
	reserved []time.Time
}

type waiter struct {
	session string
	ready   chan struct{} // closed when the slot is granted
	granted bool
	onQueue func(ahead int)

	// The queue position messages go out from their own goroutines (never under the budget's
	// lock), so they can arrive out of order: each has a number (next, under the budget's lock),
	// and one older than the last told, or any after the wait ended, is dropped.
	next   uint64
	tellMu sync.Mutex
	told   uint64
	done   atomic.Bool
}

// tell gives the waiter its position, unless a newer one was told or its wait ended.
func (w *waiter) tell(seq uint64, ahead int) {
	if w.onQueue == nil {
		return
	}
	w.tellMu.Lock()
	defer w.tellMu.Unlock()
	if w.done.Load() || seq <= w.told {
		return
	}
	w.told = seq
	w.onQueue(ahead)
}

// New builds a budget.
func New(cfg Config) *Budget {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.After == nil {
		cfg.After = time.After
	}
	if cfg.MaxWait <= 0 {
		cfg.MaxWait = MaxQueueWait
	}
	if cfg.MemoryWait <= 0 {
		cfg.MemoryWait = MemoryWait
	}
	if cfg.Logger == nil {
		cfg.Logger = new(zerolog.Nop())
	}
	return &Budget{cfg: cfg, held: map[string]bool{}}
}

func (b *Budget) limits() Limits {
	if b.cfg.Limits == nil {
		return Limits{MaxConversions: DefaultMaxConversions, Heat: DefaultHeat()}
	}
	return b.cfg.Limits()
}

// Acquire implements playbacksession.ConversionBudget.
func (b *Budget) Acquire(ctx context.Context, sessionID string, wait bool, onQueue func(int)) (func(), error) {
	if st := b.status(); !st.Ready {
		return nil, fmt.Errorf("%w: %s", playbacksession.ErrConversionUnavailable, st.Reason)
	}
	b.CheckHeat()
	lim := b.limits()
	b.mu.Lock()
	if lim.MaxConversions <= 0 {
		b.mu.Unlock()
		return nil, fmt.Errorf("%w: video conversion is turned off in the settings", playbacksession.ErrConversionUnavailable)
	}
	if b.held[sessionID] {
		b.mu.Unlock()
		return b.releaser(sessionID), nil
	}
	if b.hot {
		b.mu.Unlock()
		return nil, playbacksession.ErrConversionHot
	}
	if len(b.held) < lim.MaxConversions && len(b.queue) == 0 {
		b.held[sessionID] = true
		b.mu.Unlock()
		return b.releaser(sessionID), nil
	}
	if !wait {
		b.mu.Unlock()
		return nil, playbacksession.ErrConversionBusy
	}
	w := &waiter{session: sessionID, ready: make(chan struct{}), onQueue: onQueue, next: 1}
	b.queue = append(b.queue, w)
	ahead := len(b.queue) - 1
	b.mu.Unlock()
	w.tell(1, ahead)
	// Once Acquire returns nothing more is told: a position being told now finishes first.
	defer func() {
		w.tellMu.Lock()
		w.done.Store(true)
		w.tellMu.Unlock()
	}()

	timeout := b.cfg.After(b.cfg.MaxWait)
	select {
	case <-w.ready:
		return b.releaser(sessionID), nil
	case <-timeout:
	case <-ctx.Done():
	}
	b.mu.Lock()
	if w.granted {
		// Granted in the same instant it gave up: keep it (the caller gets its slot).
		b.mu.Unlock()
		return b.releaser(sessionID), nil
	}
	b.removeLocked(w)
	b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, playbacksession.ErrConversionBusy
}

// releaser frees the session's slot once and hands it to the next in the queue.
func (b *Budget) releaser(sessionID string) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.held, sessionID)
			b.grantLocked()
			b.mu.Unlock()
		})
	}
}

// grantLocked gives free slots to the queue, oldest first, while it isn't hot.
func (b *Budget) grantLocked() {
	lim := b.limits()
	for len(b.queue) > 0 && !b.hot && len(b.held) < lim.MaxConversions {
		w := b.queue[0]
		b.queue = b.queue[1:]
		b.held[w.session] = true
		w.granted = true
		w.done.Store(true) // a position still on its way is stale now
		close(w.ready)
	}
	for i, w := range b.queue {
		if w.onQueue != nil {
			w.next++
			go w.tell(w.next, i)
		}
	}
}

func (b *Budget) removeLocked(w *waiter) {
	for i, q := range b.queue {
		if q == w {
			b.queue = append(b.queue[:i], b.queue[i+1:]...)
			return
		}
	}
}

// Running is how many conversions hold a slot.
func (b *Budget) Running() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.held)
}

// Hot reports the heat guard's last decision and the medians it decided from.
func (b *Budget) Hot() (hot bool, cpu, gpu thermal.Reading) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hot, b.cpu, b.gpu
}

func (b *Budget) status() Status {
	if b.cfg.Status == nil {
		return Status{Reason: "the video converter hasn't been checked yet"}
	}
	return b.cfg.Status()
}

// CheckHeat feeds the guard with a new reading of the shared thermometer (once per reading:
// several callers between two readings don't count twice) and grants slots when it cooled down.
func (b *Budget) CheckHeat() {
	if b.cfg.Thermometer == nil {
		return
	}
	th := b.cfg.Thermometer()
	if th == nil {
		return
	}
	cpu, gpu, seq := th.Read()
	lim := b.limits()
	b.mu.Lock()
	if seq == b.seq {
		b.mu.Unlock()
		return
	}
	b.seq = seq
	was := b.hot
	b.hot = b.guard.Add(cpu, gpu, lim.Heat)
	cm, cok, gm, gok := b.guard.Medians()
	b.cpu, b.gpu = thermal.Reading{C: cm, OK: cok}, thermal.Reading{C: gm, OK: gok}
	warn := !cpu.OK && !gpu.OK && !b.warned
	if warn {
		b.warned = true
	}
	if was && !b.hot {
		b.grantLocked()
	}
	now := b.hot
	b.mu.Unlock()
	if warn {
		b.cfg.Logger.Warn().Msg("playback: the CPU and GPU temperatures can't be read; video conversion won't stop when the machine runs hot")
	}
	if was != now {
		ev := b.cfg.Logger.Info()
		if cok {
			ev = ev.Float64("cpuC", cm)
		}
		if gok {
			ev = ev.Float64("gpuC", gm)
		}
		if now {
			ev.Msg("playback: the machine runs hot, no new video conversion starts")
		} else {
			ev.Msg("playback: the machine cooled down, video conversions start again")
		}
	}
}

// Run reads the temperatures every HeatEvery until ctx ends (so the guard has its median of
// three readings when a conversion asks).
func (b *Budget) Run(ctx context.Context) {
	for {
		b.CheckHeat()
		select {
		case <-ctx.Done():
			return
		case <-b.cfg.After(HeatEvery):
		}
		b.mu.Lock()
		b.grantLocked() // a limit raised in the settings frees slots for the queue
		b.mu.Unlock()
	}
}

// BeforeProcess waits until the GPU has MinFreeMiB of video memory free, up to MemoryWait, before
// an ffmpeg that uses it starts. Each check that passes sets MinFreeMiB aside for ReserveFor, so
// ffmpegs starting together don't all count the same free memory. When the memory can't be read
// it lets the ffmpeg start.
func (b *Budget) BeforeProcess(ctx context.Context) error {
	if b.cfg.FreeMemoryMiB == nil {
		return nil
	}
	deadline := b.cfg.Now().Add(b.cfg.MemoryWait)
	for {
		passed, free, reserved := b.reserveMemory(ctx)
		if passed {
			return nil
		}
		if !b.cfg.Now().Before(deadline) {
			if reserved > 0 {
				return fmt.Errorf("%w: only %d MiB of video memory free, %d MiB of it kept for conversions starting now",
					playbacksession.ErrConversionBusy, free, reserved)
			}
			return fmt.Errorf("%w: only %d MiB of video memory free", playbacksession.ErrConversionBusy, free)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-b.cfg.After(time.Second):
		}
	}
}

// reserveMemory reads the free video memory and, when there is room for one more ffmpeg beside
// the reservations still running, reserves it. It returns the reading and the MiB reserved.
func (b *Budget) reserveMemory(ctx context.Context) (passed bool, free, reserved int) {
	b.memMu.Lock()
	defer b.memMu.Unlock()
	now := b.cfg.Now()
	kept := b.reserved[:0]
	for _, until := range b.reserved {
		if now.Before(until) {
			kept = append(kept, until)
		}
	}
	b.reserved = kept
	free, ok := b.cfg.FreeMemoryMiB(ctx)
	if !ok {
		return true, free, 0
	}
	reserved = len(b.reserved) * MinFreeMiB
	if free-reserved < MinFreeMiB {
		return false, free, reserved
	}
	b.reserved = append(b.reserved, now.Add(ReserveFor))
	return true, free, reserved
}
