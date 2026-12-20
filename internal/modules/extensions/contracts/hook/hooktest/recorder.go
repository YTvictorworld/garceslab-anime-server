// Package hooktest records the hook events a piece of code triggers, for characterization tests:
// which hooks run, in which order, and what their events hold.
package hooktest

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"seanime/internal/modules/extensions/contracts/hook"
	"seanime/internal/modules/extensions/contracts/hook_resolver"
	"slices"
	"strings"
	"sync"
)

// Call is one hook event: the hook's name (the manager method, "OnGetAnime"), the event's Go
// type and its JSON, as a plugin would see it.
type Call struct {
	Hook    string
	Type    string
	Payload string
}

// Recorder binds a handler to every hook of a manager and keeps the events it sees. The handler
// calls Next, so the hooks behave as without it.
type Recorder struct {
	mu    sync.Mutex
	calls []Call
}

// Record binds a recording handler to every hook ("On…" method) of m.
func Record(m hook.Manager) *Recorder {
	r := &Recorder{}
	v := reflect.ValueOf(m)
	t := v.Type()
	for i := 0; i < t.NumMethod(); i++ {
		method := t.Method(i)
		if !strings.HasPrefix(method.Name, "On") || method.Type.NumIn() != 1 {
			continue
		}
		name := method.Name
		h, ok := v.Method(i).Call(nil)[0].Interface().(*hook.Hook[hook_resolver.Resolver])
		if !ok {
			continue
		}
		h.BindFunc(func(e hook_resolver.Resolver) error {
			r.add(name, e)
			return e.Next()
		})
	}
	return r
}

func (r *Recorder) add(name string, e hook_resolver.Resolver) {
	payload, err := json.Marshal(e)
	text := string(payload)
	if err != nil {
		text = "<json error: " + err.Error() + ">"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, Call{Hook: name, Type: reflect.TypeOf(e).String(), Payload: text})
}

// Calls returns the events seen so far, in order.
func (r *Recorder) Calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Call(nil), r.calls...)
}

// Reset forgets the events seen so far.
func (r *Recorder) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = nil
}

// Names returns the hooks seen so far, in order.
func (r *Recorder) Names() []string {
	calls := r.Calls()
	names := make([]string, len(calls))
	for i, c := range calls {
		names[i] = c.Hook
	}
	return names
}

// Text is the events seen so far, one block per event, for a golden file.
//
// Hooks named in unordered are triggered from several goroutines at once (one per episode, for
// example), so their relative order changes from run to run: each run of consecutive events of
// those hooks is sorted by hook name and payload.
func (r *Recorder) Text(unordered ...string) string {
	calls := r.Calls()
	isUnordered := func(c Call) bool { return slices.Contains(unordered, c.Hook) }
	for i := 0; i < len(calls); {
		if !isUnordered(calls[i]) {
			i++
			continue
		}
		j := i
		for j < len(calls) && isUnordered(calls[j]) {
			j++
		}
		slices.SortStableFunc(calls[i:j], func(a, b Call) int {
			return cmp.Or(cmp.Compare(a.Hook, b.Hook), cmp.Compare(a.Payload, b.Payload))
		})
		i = j
	}
	var b strings.Builder
	for i, c := range calls {
		fmt.Fprintf(&b, "%d. %s (%s)\n   %s\n", i+1, c.Hook, c.Type, c.Payload)
	}
	return b.String()
}

// Golden is the subset of testing.TB that AssertGolden uses.
type Golden interface {
	Helper()
	Fatalf(format string, args ...any)
}

// AssertGolden compares got with the golden file at path. With UPDATE_HOOK_GOLDEN=1 it rewrites
// the file instead (run once on purpose, then review the diff).
func AssertGolden(t Golden, path string, got string) {
	t.Helper()
	if os.Getenv("UPDATE_HOOK_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("hooktest: %v", err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("hooktest: %v", err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("hooktest: missing golden file %s (run with UPDATE_HOOK_GOLDEN=1 once on purpose): %v", path, err)
	}
	if string(want) != got {
		t.Fatalf("hooktest: hook events differ from %s\n--- want\n%s\n--- got\n%s", path, want, got)
	}
}
