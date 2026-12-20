package hook

import (
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"seanime/internal/util"
	"testing"
)

// BenchmarkManagerTrigger is one event through a manager's hook with three Go handlers (S-18b (d):
// compare before and after passing the manager in instead of reading the global one).
func BenchmarkManagerTrigger(b *testing.B) {
	m := NewHookManager(NewHookManagerOptions{Logger: util.NewLogger()})
	for range 3 {
		m.OnGetAnime().BindFunc(func(e hook_resolver.Resolver) error { return e.Next() })
	}
	event := &hook_resolver.Event{}
	b.ReportAllocs()
	for b.Loop() {
		if err := m.OnGetAnime().Trigger(event); err != nil {
			b.Fatal(err)
		}
	}
}
