// Package bank is the extension bank (extension.UnifiedBank): the loaded extensions, shared by
// the whole server, with its change notices sent through the server's event bus (refactor step
// S-18b (c); the bank was a struct in the extension contracts, with its own subscriber channels).
package bank

import (
	"seanime/internal/shared/eventbus"
	"sync"

	extension "seanime/internal/modules/extensions/contracts"

	"github.com/rs/zerolog"
)

// The bank's topics on the event bus. The notices are state events ("the extensions changed"):
// subscribers read the bank again when one arrives, so each subscription keeps only the latest
// notice it hasn't read (eventbus.KeepLatest).
func extensionAddedTopic() eventbus.Topic[extension.ExtensionAdded] {
	return eventbus.NewTopic[extension.ExtensionAdded]("extensions.extension-added")
}

func extensionRemovedTopic() eventbus.Topic[extension.ExtensionRemoved] {
	return eventbus.NewTopic[extension.ExtensionRemoved]("extensions.extension-removed")
}

func customSourcesChangedTopic() eventbus.Topic[extension.CustomSourcesChanged] {
	return eventbus.NewTopic[extension.CustomSourcesChanged]("extensions.custom-sources-changed")
}

// Bank implements extension.UnifiedBank.
type Bank struct {
	bus        *eventbus.Bus
	extensions *bankMap[string, extension.BaseExtension]
	// removeMu makes RemoveExternalExtensions one step against another one (as the bank's lock
	// did before); Set, Get, Delete and Range only use the map's own lock, as before.
	removeMu sync.Mutex
}

var _ extension.UnifiedBank = (*Bank)(nil)

// New returns an empty bank that sends its change notices through bus.
func New(bus *eventbus.Bus) *Bank {
	return &Bank{
		bus:        bus,
		extensions: newBankMap[string, extension.BaseExtension](),
	}
}

// Set adds or replaces the extension under id, then notifies (before returning, so only the
// subscribers there are now hear about it; #72).
func (b *Bank) Set(id string, ext extension.BaseExtension) {
	b.extensions.Set(id, ext)

	eventbus.Publish(b.bus, extensionAddedTopic(), extension.ExtensionAdded{ID: id, Type: ext.GetType()})
	if ext.GetType() == extension.TypeCustomSource {
		eventbus.Publish(b.bus, customSourcesChangedTopic(), extension.CustomSourcesChanged{ID: id})
	}
}

func (b *Bank) Get(id string) (extension.BaseExtension, bool) {
	return b.extensions.Get(id)
}

// Delete removes the extension under id, if there is one, then notifies.
func (b *Bank) Delete(id string) {
	ext, ok := b.extensions.Get(id)
	if !ok {
		return
	}
	b.extensions.Delete(id)

	eventbus.Publish(b.bus, extensionRemovedTopic(), extension.ExtensionRemoved{ID: id, Type: ext.GetType()})
	if ext.GetType() == extension.TypeCustomSource {
		eventbus.Publish(b.bus, customSourcesChangedTopic(), extension.CustomSourcesChanged{ID: id})
	}
}

func (b *Bank) Range(f func(id string, ext extension.BaseExtension) bool) {
	b.extensions.Range(f)
}

func (b *Bank) RemoveExternalExtensions() {
	b.removeMu.Lock()
	defer b.removeMu.Unlock()

	var ids []string
	b.extensions.Range(func(id string, ext extension.BaseExtension) bool {
		if ext.GetManifestURI() != "builtin" {
			ids = append(ids, id)
		}
		return true
	})

	for _, id := range ids {
		b.Delete(id)
	}
}

// Subscribe subscribes name to the topics of the given notices (all three when none is given).
// Asking only for the notices a subscriber reads keeps unread notices from being replaced (and
// logged as dropped) on the topics it ignores. After the bus is closed (shutdown), it returns a
// subscriber whose channels are already closed, as they would be had it subscribed just before.
func (b *Bank) Subscribe(name string, notices ...extension.BankNotice) extension.BankSubscriber {
	if len(notices) == 0 {
		notices = []extension.BankNotice{extension.NoticeExtensionAdded, extension.NoticeExtensionRemoved, extension.NoticeCustomSourcesChanged}
	}
	opts := eventbus.Options{Name: name, Policy: eventbus.KeepLatest}
	s := &subscriber{}
	var err error
	for _, n := range notices {
		switch n {
		case extension.NoticeExtensionAdded:
			if s.added == nil {
				s.added, err = eventbus.Subscribe(b.bus, extensionAddedTopic(), opts)
			}
		case extension.NoticeExtensionRemoved:
			if s.removed == nil {
				s.removed, err = eventbus.Subscribe(b.bus, extensionRemovedTopic(), opts)
			}
		case extension.NoticeCustomSourcesChanged:
			if s.custom == nil {
				s.custom, err = eventbus.Subscribe(b.bus, customSourcesChangedTopic(), opts)
			}
		}
		if err != nil {
			s.Unsubscribe()
			return closedSubscriber(notices)
		}
	}
	return s
}

// subscriber is a subscription to some of the bank's topics (nil: not asked for).
type subscriber struct {
	added   *eventbus.Subscription[extension.ExtensionAdded]
	removed *eventbus.Subscription[extension.ExtensionRemoved]
	custom  *eventbus.Subscription[extension.CustomSourcesChanged]
}

func (s *subscriber) OnExtensionAdded() <-chan extension.ExtensionAdded {
	if s.added == nil {
		return nil
	}
	return s.added.C()
}

func (s *subscriber) OnExtensionRemoved() <-chan extension.ExtensionRemoved {
	if s.removed == nil {
		return nil
	}
	return s.removed.C()
}

func (s *subscriber) OnCustomSourcesChanged() <-chan extension.CustomSourcesChanged {
	if s.custom == nil {
		return nil
	}
	return s.custom.C()
}

func (s *subscriber) Unsubscribe() {
	if s.added != nil {
		s.added.Unsubscribe()
	}
	if s.removed != nil {
		s.removed.Unsubscribe()
	}
	if s.custom != nil {
		s.custom.Unsubscribe()
	}
}

// closedSub is the subscriber of a bank whose bus is closed: the channels it asked for are
// closed, the others nil.
type closedSub struct {
	added   chan extension.ExtensionAdded
	removed chan extension.ExtensionRemoved
	custom  chan extension.CustomSourcesChanged
}

func closedSubscriber(notices []extension.BankNotice) extension.BankSubscriber {
	s := &closedSub{}
	for _, n := range notices {
		switch n {
		case extension.NoticeExtensionAdded:
			if s.added == nil {
				s.added = make(chan extension.ExtensionAdded)
				close(s.added)
			}
		case extension.NoticeExtensionRemoved:
			if s.removed == nil {
				s.removed = make(chan extension.ExtensionRemoved)
				close(s.removed)
			}
		case extension.NoticeCustomSourcesChanged:
			if s.custom == nil {
				s.custom = make(chan extension.CustomSourcesChanged)
				close(s.custom)
			}
		}
	}
	return s
}

func (s *closedSub) OnExtensionAdded() <-chan extension.ExtensionAdded {
	if s.added == nil {
		return nil
	}
	return s.added
}

func (s *closedSub) OnExtensionRemoved() <-chan extension.ExtensionRemoved {
	if s.removed == nil {
		return nil
	}
	return s.removed
}

func (s *closedSub) OnCustomSourcesChanged() <-chan extension.CustomSourcesChanged {
	if s.custom == nil {
		return nil
	}
	return s.custom
}

func (s *closedSub) Unsubscribe() {}

// NewStandalone returns a bank with an event bus of its own, for tests and tools that run without
// the server's bus.
func NewStandalone() *Bank {
	return New(eventbus.New(zerolog.Nop()))
}
