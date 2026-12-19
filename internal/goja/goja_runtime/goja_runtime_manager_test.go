package goja_runtime

import (
	"context"
	"testing"

	gojautil "seanime/internal/util/goja"

	"github.com/dop251/goja"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#154): a hook holds its runtime's RuntimeLock while it runs, so callbacks bound
// to that runtime wait for it.
func TestRunHoldsTheRuntimeLock(t *testing.T) {
	logger := zerolog.Nop()
	m := NewManager(&logger)
	_, err := m.NewPrivatePool("ext", goja.New)
	require.NoError(t, err)

	require.NoError(t, m.Run(context.Background(), "ext", func(vm *goja.Runtime) error {
		require.False(t, gojautil.RuntimeLock(vm).TryLock(), "the runtime lock is free while the hook runs")
		return nil
	}))
}

// A pooled runtime whose lock is taken (a callback is running on it, possibly on this goroutine,
// e.g. a watch callback that triggers a hook) is skipped, not waited for: Run doesn't block and
// uses another runtime.
func TestRunSkipsRuntimesBusyWithCallbacks(t *testing.T) {
	logger := zerolog.Nop()
	m := NewManager(&logger)
	pool, err := m.NewPrivatePool("ext", goja.New)
	require.NoError(t, err)

	// Take every pooled runtime and mark it busy, as a running callback would.
	var busy []*goja.Runtime
	for {
		v := pool.sp.Get()
		if v == nil {
			break
		}
		r := v.(*goja.Runtime)
		gojautil.RuntimeLock(r).Lock()
		busy = append(busy, r)
	}
	require.NotEmpty(t, busy)
	for _, r := range busy {
		pool.sp.Put(r)
	}

	var used *goja.Runtime
	require.NoError(t, m.Run(context.Background(), "ext", func(vm *goja.Runtime) error {
		used = vm
		return nil
	}))
	require.NotContains(t, busy, used)
	require.EqualValues(t, 1, pool.Stats()["created"])

	for _, r := range busy {
		gojautil.RuntimeLock(r).Unlock()
	}
}

// Garceslab Anime (#285): each load of an extension gets its own pool, and deleting the pool of an
// earlier load leaves the pool of the next one registered. An unloaded load's pool runs nothing.
func TestDeletePoolKeepsTheNextLoadsPool(t *testing.T) {
	logger := zerolog.Nop()
	m := NewManager(&logger)
	old, err := m.NewPrivatePool("ext", goja.New)
	require.NoError(t, err)
	next, err := m.NewPrivatePool("ext", goja.New)
	require.NoError(t, err)
	require.NotSame(t, old, next)

	m.DeletePool("ext", old)

	current, ok := m.getPluginPool("ext")
	require.True(t, ok)
	require.Same(t, next, current)
	require.NoError(t, m.Run(context.Background(), "ext", func(*goja.Runtime) error { return nil }))
	require.Error(t, old.Run(context.Background(), func(*goja.Runtime) error { return nil }))

	m.DeletePool("ext", next)
	_, ok = m.getPluginPool("ext")
	require.False(t, ok)
}
