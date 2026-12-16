package extension

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// newBankTestCustomSource returns an extension the bank treats as a custom source: the bank only
// looks at its type. (The custom source wrapper stays in internal/extension until the AniList
// types it uses have a contracts package, so this package can't import it.)
func newBankTestCustomSource(id string) BaseExtension {
	return NewAnimeTorrentProviderExtension(&Extension{ID: id, Type: TypeCustomSource}, nil)
}

// Verifies that a subscriber whose buffers are full doesn't block the bank's notifications, and that
// unsubscribing while notifications are still pending doesn't panic (#72). Notifications used to
// block on a full buffer while holding the subscriber's lock, and Unsubscribe then closed the channel
// under them: "send on closed channel".
func TestBankUnsubscribeWithFullBuffersDoesNotPanic(t *testing.T) {
	bank := NewUnifiedBank()
	sub := bank.Subscribe("idle")
	ext := newBankTestCustomSource("demo-ext")

	// Nobody reads the channels, so more changes than the buffers hold leave notifications pending.
	for range cap(sub.customSourcesChangedCh) + 50 {
		bank.Set("demo-ext", ext)
	}
	require.Eventually(t, func() bool {
		return len(sub.customSourcesChangedCh) == cap(sub.customSourcesChangedCh)
	}, 5*time.Second, time.Millisecond)

	bank.Unsubscribe("idle")

	// The bank keeps working, and a new subscriber still hears about changes.
	other := bank.Subscribe("other")
	t.Cleanup(func() { bank.Unsubscribe("other") })
	bank.Delete("demo-ext")
	select {
	case <-other.OnCustomSourcesChanged():
	case <-time.After(5 * time.Second):
		t.Fatal("subscriber was not told that a custom source was removed")
	}
}

// Verifies that a subscriber that only reads custom source changes keeps getting them after many
// other changes (it never reads the added/removed channels, like the custom source manager).
func TestBankNotifiesCustomSourceChangesAfterManyChanges(t *testing.T) {
	bank := NewUnifiedBank()
	sub := bank.Subscribe("custom-only")
	t.Cleanup(func() { bank.Unsubscribe("custom-only") })
	ext := newBankTestCustomSource("demo-ext")

	for range cap(sub.extensionAddedCh) + 50 {
		bank.Set("demo-ext", ext)
	}
	// Drain what arrived, then make sure the next change still gets through.
	require.Eventually(t, func() bool {
		for {
			select {
			case <-sub.OnCustomSourcesChanged():
			default:
				return len(sub.extensionAddedCh) == cap(sub.extensionAddedCh)
			}
		}
	}, 5*time.Second, time.Millisecond)

	bank.Delete("demo-ext")
	select {
	case <-sub.OnCustomSourcesChanged():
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
	bank := NewUnifiedBank()
	before := bank.Subscribe("before")
	t.Cleanup(func() { bank.Unsubscribe("before") })

	for i := range 20 {
		bank.Set(fmt.Sprintf("ext-%d", i), newBankTestCustomSource(fmt.Sprintf("ext-%d", i)))
	}
	// Already signalled when Set returns.
	require.Len(t, before.customSourcesChangedCh, 20)
	require.Len(t, before.extensionAddedCh, 20)

	after := bank.Subscribe("after")
	t.Cleanup(func() { bank.Unsubscribe("after") })
	// Nothing can arrive later for changes made before it subscribed. (Checked over a short
	// window: on the old code the pending notifications show up within microseconds.)
	require.Never(t, func() bool {
		return len(after.customSourcesChangedCh) > 0 || len(after.extensionAddedCh) > 0
	}, 100*time.Millisecond, time.Millisecond)

	bank.Delete("ext-0")
	require.Len(t, after.extensionRemovedCh, 1)
	require.Len(t, after.customSourcesChangedCh, 1)
}
