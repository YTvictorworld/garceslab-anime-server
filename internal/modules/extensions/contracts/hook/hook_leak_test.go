package hook

import (
	"sync/atomic"
	"testing"

	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"seanime/internal/testutil/leakcheck"
)

// Garceslab Anime (#271): a handler that was unbound (a plugin unloaded) must not stay referenced
// by the hook, or everything its function holds (the plugin and its JavaScript runtimes) stays in
// memory until another handler takes its slot.
func TestUnbindReleasesTheHandler(t *testing.T) {
	h := Hook[*hook_resolver.Event]{}
	keep := h.BindFunc(func(e *hook_resolver.Event) error { return e.Next() })

	var freed atomic.Int32
	ids := make([]string, 0, 2)
	for range 2 {
		owner := new([64]byte) // what the plugin's handler holds
		leakcheck.Track(owner, &freed)
		ids = append(ids, h.BindFunc(func(e *hook_resolver.Event) error {
			_ = owner[0]
			return e.Next()
		}))
	}

	h.Unbind(ids...)
	if got := h.Length(); got != 1 {
		t.Fatalf("%d handlers left, want 1", got)
	}
	leakcheck.Collected(t, &freed, 2)

	h.Unbind(keep)
	if got := h.Length(); got != 0 {
		t.Fatalf("%d handlers left, want 0", got)
	}
}
