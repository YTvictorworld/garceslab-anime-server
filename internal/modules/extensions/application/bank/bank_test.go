package bank

import (
	"fmt"
	"sync"
	"testing"
	"time"

	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/shared/eventbus"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func newTestBank(t *testing.T) (*Bank, *eventbus.Bus) {
	t.Helper()
	bus := eventbus.New(zerolog.Nop())
	t.Cleanup(bus.Close)
	return New(bus), bus
}

// newBankTestCustomSource returns an extension the bank treats as a custom source: the bank only
// looks at its type.
func newBankTestCustomSource(id string) extension.BaseExtension {
	return extension.NewAnimeTorrentProviderExtension(&extension.Extension{ID: id, Type: extension.TypeCustomSource}, nil)
}

func pendingCount[T any](ch <-chan T) int {
	n := 0
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return n
			}
			n++
		default:
			return n
		}
	}
}

// Verifies that a subscriber that reads nothing doesn't block the bank's notices, and that
// unsubscribing while notices are pending doesn't panic (#72). Notices used to block on a full
// buffer while holding the subscriber's lock, and Unsubscribe then closed the channel under them:
// "send on closed channel".
func TestBankUnsubscribeWithFullBuffersDoesNotPanic(t *testing.T) {
	bank, _ := newTestBank(t)
	sub := bank.Subscribe("idle")
	ext := newBankTestCustomSource("demo-ext")

	// Nobody reads the channels: more changes than any buffer holds.
	for range 150 {
		bank.Set("demo-ext", ext)
	}
	sub.Unsubscribe()

	// The bank keeps working, and a new subscriber still hears about changes.
	other := bank.Subscribe("other")
	t.Cleanup(other.Unsubscribe)
	bank.Delete("demo-ext")
	select {
	case <-other.OnCustomSourcesChanged():
	case <-time.After(5 * time.Second):
		t.Fatal("subscriber was not told that a custom source was removed")
	}
}

// Verifies that a subscriber that only reads custom source changes keeps getting them after many
// other changes (it never reads the added/removed notices, like the custom source manager).
func TestBankNotifiesCustomSourceChangesAfterManyChanges(t *testing.T) {
	bank, _ := newTestBank(t)
	sub := bank.Subscribe("custom-only")
	t.Cleanup(sub.Unsubscribe)
	ext := newBankTestCustomSource("demo-ext")

	for range 150 {
		bank.Set("demo-ext", ext)
	}
	// One notice waits (a newer one replaces an unread one); read it, then make sure the next
	// change still gets through.
	require.Equal(t, 1, pendingCount(sub.OnCustomSourcesChanged()))

	bank.Delete("demo-ext")
	select {
	case ev := <-sub.OnCustomSourcesChanged():
		require.Equal(t, extension.CustomSourcesChanged{ID: "demo-ext"}, ev)
	case <-time.After(5 * time.Second):
		t.Fatal("custom source change was not delivered after many earlier changes")
	}
}

// Verifies who is told about a change (#72): the subscribers there are when Set or Delete
// returns, and not one that subscribes afterwards. Set used to notify from a goroutine, so a
// subscriber created right after it (a new custom source manager, a torrent repository) was told
// about a change it had already seen and reloaded for nothing, emptying its lists or caches
// while they were in use.
func TestBankNotifiesOnlyCurrentSubscribers(t *testing.T) {
	bank, _ := newTestBank(t)
	before := bank.Subscribe("before")
	t.Cleanup(before.Unsubscribe)

	for i := range 20 {
		bank.Set(fmt.Sprintf("ext-%d", i), newBankTestCustomSource(fmt.Sprintf("ext-%d", i)))
	}
	// Already signalled when Set returns (the latest notice of each kind).
	require.Equal(t, 1, pendingCount(before.OnCustomSourcesChanged()))
	require.Equal(t, 1, pendingCount(before.OnExtensionAdded()))

	after := bank.Subscribe("after")
	t.Cleanup(after.Unsubscribe)
	// Nothing can arrive later for changes made before it subscribed.
	require.Never(t, func() bool {
		return len(after.OnCustomSourcesChanged()) > 0 || len(after.OnExtensionAdded()) > 0
	}, 100*time.Millisecond, time.Millisecond)

	bank.Delete("ext-0")
	require.Equal(t, 1, pendingCount(after.OnExtensionRemoved()))
	require.Equal(t, 1, pendingCount(after.OnCustomSourcesChanged()))
}

// Verifies the notices carry what changed.
func TestBankNoticesSayWhatChanged(t *testing.T) {
	bank, _ := newTestBank(t)
	sub := bank.Subscribe("all")
	t.Cleanup(sub.Unsubscribe)

	plugin := extension.NewPluginExtension(&extension.Extension{ID: "p", Type: extension.TypePlugin})
	bank.Set("p", plugin)
	require.Equal(t, extension.ExtensionAdded{ID: "p", Type: extension.TypePlugin}, <-sub.OnExtensionAdded())
	require.Zero(t, pendingCount(sub.OnCustomSourcesChanged()))
	bank.Delete("p")
	require.Equal(t, extension.ExtensionRemoved{ID: "p", Type: extension.TypePlugin}, <-sub.OnExtensionRemoved())
}

// Verifies that a subscriber only gets the notices it asked for: the others' channels are nil,
// so unread notices it doesn't care about aren't kept (and logged as dropped) for it.
func TestBankSubscribeOnlyToTheAskedNotices(t *testing.T) {
	bank, _ := newTestBank(t)
	sub := bank.Subscribe("custom", extension.NoticeCustomSourcesChanged)
	t.Cleanup(sub.Unsubscribe)
	require.Nil(t, sub.OnExtensionAdded())
	require.Nil(t, sub.OnExtensionRemoved())

	bank.Set("c", newBankTestCustomSource("c"))
	require.Equal(t, extension.CustomSourcesChanged{ID: "c"}, <-sub.OnCustomSourcesChanged())

	torrents := bank.Subscribe("torrents", extension.NoticeExtensionAdded, extension.NoticeExtensionRemoved, extension.NoticeExtensionAdded)
	t.Cleanup(torrents.Unsubscribe)
	require.Nil(t, torrents.OnCustomSourcesChanged())
	bank.Delete("c")
	require.Equal(t, extension.ExtensionRemoved{ID: "c", Type: extension.TypeCustomSource}, <-torrents.OnExtensionRemoved())
}

// Verifies what subscribers see when the server's bus closes on shutdown: their channels close (so
// their loops end), a later subscriber gets closed channels, and the bank still holds and serves
// extensions.
func TestBankAfterTheBusCloses(t *testing.T) {
	bank, bus := newTestBank(t)
	sub := bank.Subscribe("before-close")
	bus.Close()

	for _, closed := range []func() bool{
		func() bool { _, ok := <-sub.OnExtensionAdded(); return !ok },
		func() bool { _, ok := <-sub.OnExtensionRemoved(); return !ok },
		func() bool { _, ok := <-sub.OnCustomSourcesChanged(); return !ok },
	} {
		require.True(t, closed())
	}
	sub.Unsubscribe() // harmless after the bus closed

	late := bank.Subscribe("after-close", extension.NoticeCustomSourcesChanged)
	_, ok := <-late.OnCustomSourcesChanged()
	require.False(t, ok)
	require.Nil(t, late.OnExtensionAdded())
	late.Unsubscribe()

	bank.Set("c", newBankTestCustomSource("c"))
	got, ok := bank.Get("c")
	require.True(t, ok)
	require.Equal(t, "c", got.GetID())
}

// Verifies that changes, lookups, subscribing and unsubscribing at the same time don't race or
// panic (run with -race).
func TestBankConcurrentUse(t *testing.T) {
	bank, _ := newTestBank(t)
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Add(3)
		go func() {
			defer wg.Done()
			for i := range 200 {
				id := fmt.Sprintf("ext-%d-%d", w, i%7)
				bank.Set(id, newBankTestCustomSource(id))
				bank.Delete(id)
			}
		}()
		go func() {
			defer wg.Done()
			for i := range 200 {
				sub := bank.Subscribe(fmt.Sprintf("sub-%d-%d", w, i))
				_ = pendingCount(sub.OnCustomSourcesChanged())
				sub.Unsubscribe()
				sub.Unsubscribe()
			}
		}()
		go func() {
			defer wg.Done()
			for range 200 {
				bank.Range(func(string, extension.BaseExtension) bool { return true })
				bank.RemoveExternalExtensions()
			}
		}()
	}
	wg.Wait()
}
