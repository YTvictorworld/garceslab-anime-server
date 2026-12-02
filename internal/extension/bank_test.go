package extension

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func newBankTestCustomSource(id string) CustomSourceExtension {
	return NewCustomSourceExtension(&Extension{ID: id, Type: TypeCustomSource}, nil)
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
