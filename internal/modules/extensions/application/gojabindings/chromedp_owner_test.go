package goja_bindings

import (
	"testing"
	"time"

	gojautil "seanime/internal/modules/extensions/application/gojautil"
	"sync"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

// Garceslab Anime (#154): ChromeDP settles its promises on vm from its response goroutine. Without
// a scheduler, vm is owned through its RuntimeLock (a provider call or a plugin hook holds it while
// it runs JS), so the response goroutine waits for that lock. Before, it ran the callback right
// away, at the same time as the owner.
func TestChromeDPResponsesWaitForTheRuntimeOwner(t *testing.T) {
	vm := goja.New()
	lock := new(sync.Mutex) // the runtime's lock
	c := BindChromeDP(vm, lock)
	t.Cleanup(c.Close)

	lock.Lock() // the owner is using vm

	ran := make(chan struct{})
	// The result arrives on another goroutine, which waits for the owner.
	go c.respond(func() { close(ran) })

	select {
	case <-ran:
		lock.Unlock()
		t.Fatal("the ChromeDP response ran while the runtime's owner held it")
	case <-time.After(50 * time.Millisecond):
	}
	lock.Unlock()
	<-ran
}

// With a scheduler (the plugin UI runtime), responses run as scheduler jobs.
func TestChromeDPResponsesRunOnTheScheduler(t *testing.T) {
	vm := goja.New()
	s := gojautil.NewScheduler()
	t.Cleanup(s.Stop)
	c := BindChromeDPWithScheduler(vm, s)
	t.Cleanup(c.Close)

	ran := make(chan struct{})
	require.NoError(t, s.Schedule(func() error {
		c.respond(func() { close(ran) })
		select {
		case <-ran:
			t.Error("the ChromeDP response ran during another scheduler job")
		case <-time.After(50 * time.Millisecond):
		}
		return nil
	}))
	<-ran
}
