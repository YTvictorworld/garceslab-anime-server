package goja_runtime

import (
	"context"
	"fmt"
	"runtime"
	gojautil "seanime/internal/modules/extensions/application/gojautil"
	"sync"
	"sync/atomic"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
)

// Manager manages a shared pool of Goja runtimes for all extensions.
type Manager struct {
	// Garceslab Anime (#285): pluginPools is guarded by poolsMu, and each entry belongs to one
	// load of the extension: a pool is deleted only by the load that created it (DeletePool), so
	// the unload of a previous load can never delete or reuse the pool of the next one.
	pluginPools map[string]*Pool
	poolsMu     sync.Mutex
	basePool    *Pool
	logger      *zerolog.Logger
	// Garceslab Anime (S-18b (e)): locks holds the lock of each runtime of this manager's pools
	// (RuntimeLock); it was a package-level registry in gojautil.
	locks gojautil.RuntimeLocks
}

type Pool struct {
	sp      sync.Pool
	factory func() *goja.Runtime
	logger  *zerolog.Logger
	locks   *gojautil.RuntimeLocks // the manager's, see Manager.RuntimeLock
	size    int32
	metrics metrics
	// Garceslab Anime (#285): closed is set when the load that owns the pool is unloaded. Run
	// refuses to run hooks on it and Put no longer keeps runtimes (they run the unloaded code).
	closed atomic.Bool
}

// metrics holds counters for pool stats.
type metrics struct {
	prewarmed   atomic.Int64
	created     atomic.Int64
	reused      atomic.Int64
	timeouts    atomic.Int64
	invocations atomic.Int64
}

func NewManager(logger *zerolog.Logger) *Manager {
	return &Manager{
		logger:      logger,
		pluginPools: make(map[string]*Pool),
	}
}

// NewPrivatePool creates a new pool for one load of the given extension and registers it under
// its ID. The pool's runtimes come from initFn, so they run this load's code.
//
// Garceslab Anime (#285): it used to return the pool already registered under the ID, if any. An
// extension reloaded before that pool was deleted (an extension provider never deleted it; a
// plugin's reload deleted it in the background) kept the old load's runtimes: the old code, bound
// to the old load's stopped store and scheduler.
func (m *Manager) NewPrivatePool(extID string, initFn func() *goja.Runtime) (*Pool, error) {
	pool := newPool(5, initFn, m.logger, &m.locks)
	m.poolsMu.Lock()
	if m.pluginPools == nil { // a Manager not made by NewManager
		m.pluginPools = make(map[string]*Pool)
	}
	m.pluginPools[extID] = pool
	m.poolsMu.Unlock()
	return pool, nil
}

// RuntimeLock returns the lock of vm, a runtime of this manager's pools (or one whose callbacks
// must be serialised with them): the same one the pool takes while a hook runs on vm, and the
// one the bindings that deliver results from other goroutines (BindFetch, BindChromeDP) are
// given.
//
// Garceslab Anime (S-18b (e)): it was gojautil.RuntimeLock, a package-level registry.
func (m *Manager) RuntimeLock(vm *goja.Runtime) *sync.Mutex {
	return m.locks.For(vm)
}

func (m *Manager) getPluginPool(extID string) (*Pool, bool) {
	m.poolsMu.Lock()
	defer m.poolsMu.Unlock()
	pool, ok := m.pluginPools[extID]
	return pool, ok
}

// DeletePool closes pool, the pool of one load of the extension, drops its runtimes, and
// unregisters it if it is still the extension's current pool (a later load's pool stays).
func (m *Manager) DeletePool(extID string, pool *Pool) {
	if pool == nil {
		return
	}
	m.logger.Trace().Msgf("plugin: Deleting pool for extension %s", extID)
	pool.closed.Store(true)

	m.poolsMu.Lock()
	if current, ok := m.pluginPools[extID]; ok && current == pool {
		delete(m.pluginPools, extID)
	}
	m.poolsMu.Unlock()

	// Drain the pool
	interruptedCount := 0
	for {
		runtimeV := pool.sp.Get()
		if runtimeV == nil {
			break
		}
		runtime, ok := runtimeV.(*goja.Runtime)
		if !ok {
			break
		}
		runtime.ClearInterrupt()
		interruptedCount++
	}
	m.logger.Debug().Msgf("plugin: Dropped %d runtimes in pool for extension %s", interruptedCount, extID)
	runtime.GC()
}

// GetOrCreateSharedPool returns the shared pool.
func (m *Manager) GetOrCreateSharedPool(initFn func() *goja.Runtime) (*Pool, error) {
	if m.basePool == nil {
		m.basePool = newPool(15, initFn, m.logger, &m.locks)
	}
	return m.basePool, nil
}

// Run borrows a runtime from the extension's current pool and runs fn on it (see Pool.Run).
func (m *Manager) Run(ctx context.Context, extID string, fn func(*goja.Runtime) error) error {
	pool, ok := m.getPluginPool(extID)
	if !ok {
		return fmt.Errorf("plugin pool not found for extension ID: %s", extID)
	}
	return pool.Run(ctx, fn)
}

// Run borrows a runtime from the pool and runs fn on it (plugin hooks).
//
// Garceslab Anime (#154): fn runs while holding the runtime's lock (Manager.RuntimeLock), the lock that
// callbacks bound to that runtime (its RuntimeQueue, BindFetch's request goroutines) take too, so they
// never run on it at the same time as fn. A pooled runtime whose lock is taken (one of those
// callbacks is running on it, maybe on this very goroutine, e.g. a watch callback that triggers a
// hook) is skipped rather than waited for, so a hook never blocks on a callback.
//
// Garceslab Anime (#285): a plugin's hooks run on the pool of their own load, never on the pool
// registered under the plugin's ID (a newer load's), and not at all once their load is unloaded.
func (p *Pool) Run(ctx context.Context, fn func(*goja.Runtime) error) error {
	if p.closed.Load() {
		return fmt.Errorf("plugin pool closed: the plugin was unloaded")
	}
	runtime, lock, err := p.getOwned(ctx)
	p.metrics.invocations.Add(1)
	if err != nil {
		return err
	}
	defer p.Put(runtime)
	defer lock.Unlock()
	return fn(runtime)
}

func (m *Manager) RunShared(ctx context.Context, fn func(*goja.Runtime) error) error {
	runtime, err := m.basePool.Get(ctx)
	if err != nil {
		return err
	}
	defer m.basePool.Put(runtime)
	return fn(runtime)
}

func (m *Manager) GetLogger() *zerolog.Logger {
	return m.logger
}

func (m *Manager) PrintPluginPoolMetrics(extID string) {
	pool, ok := m.getPluginPool(extID)
	if !ok {
		return
	}
	stats := pool.Stats()
	m.logger.Trace().
		Int64("prewarmed", stats["prewarmed"]).
		Int64("created", stats["created"]).
		Int64("reused", stats["reused"]).
		Int64("timeouts", stats["timeouts"]).
		Int64("invocations", stats["invocations"]).
		Msg("goja runtime: VM Pool Metrics")
}

func (m *Manager) PrintBasePoolMetrics() {
	if m.basePool == nil {
		return
	}
	stats := m.basePool.Stats()
	m.logger.Trace().
		Int64("prewarmed", stats["prewarmed"]).
		Int64("created", stats["created"]).
		Int64("reused", stats["reused"]).
		Int64("invocations", stats["invocations"]).
		Int64("timeouts", stats["timeouts"]).
		Msg("goja runtime: Base VM Pool Metrics")
}

// newPool creates a new Pool using sync.Pool, pre-warming it with size items.
func newPool(size int32, initFn func() *goja.Runtime, logger *zerolog.Logger, locks *gojautil.RuntimeLocks) *Pool {
	p := &Pool{
		factory: initFn,
		logger:  logger,
		locks:   locks,
		size:    size,
	}

	// p.sp.New = func() interface{} {
	// 	runtime := initFn()
	// 	p.metrics.created.Add(1)
	// 	return runtime
	// }

	p.sp.New = func() any {
		return nil
	}

	// Pre-warm the pool
	logger.Trace().Int32("size", size).Msg("goja runtime: Pre-warming pool")
	for i := int32(0); i < size; i++ {
		r := initFn()
		p.sp.Put(r)
		p.metrics.prewarmed.Add(1)
	}

	return p
}

// Get retrieves a runtime from the pool or creates a new one. It respects the context for cancellation.
func (p *Pool) Get(ctx context.Context) (*goja.Runtime, error) {
	v := p.sp.Get()
	if v == nil {
		// If sync.Pool.New returned nil or context canceled, try factory manually.
		select {
		case <-ctx.Done():
			p.metrics.timeouts.Add(1)
			return nil, ctx.Err()
		default:
		}
		runtime := p.factory()
		p.metrics.created.Add(1)
		return runtime, nil
	}
	p.metrics.reused.Add(1)
	return v.(*goja.Runtime), nil
}

// getOwned returns a runtime from the pool, or a new one, whose runtime lock (Manager.RuntimeLock)
// the caller now holds.
// Pooled runtimes whose lock is held elsewhere go back to the pool untouched.
func (p *Pool) getOwned(ctx context.Context) (*goja.Runtime, *sync.Mutex, error) {
	var busy []*goja.Runtime
	defer func() {
		for _, r := range busy {
			p.sp.Put(r)
		}
	}()
	for {
		v := p.sp.Get()
		if v == nil {
			break
		}
		r := v.(*goja.Runtime)
		lock := p.locks.For(r)
		if lock.TryLock() {
			p.metrics.reused.Add(1)
			return r, lock, nil
		}
		busy = append(busy, r)
	}

	select {
	case <-ctx.Done():
		p.metrics.timeouts.Add(1)
		return nil, nil, ctx.Err()
	default:
	}
	r := p.factory()
	p.metrics.created.Add(1)
	lock := p.locks.For(r)
	lock.Lock() // new, nobody else has it
	return r, lock, nil
}

// Put returns a runtime to the pool after clearing its interrupt. A closed pool drops it.
func (p *Pool) Put(runtime *goja.Runtime) {
	if runtime == nil || p.closed.Load() {
		return
	}
	runtime.ClearInterrupt()
	p.sp.Put(runtime)
}

// Stats returns pool metrics as a map.
func (p *Pool) Stats() map[string]int64 {
	return map[string]int64{
		"prewarmed":   p.metrics.prewarmed.Load(),
		"invocations": p.metrics.invocations.Load(),
		"created":     p.metrics.created.Load(),
		"reused":      p.metrics.reused.Load(),
		"timeouts":    p.metrics.timeouts.Load(),
	}
}
