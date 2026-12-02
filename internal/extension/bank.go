package extension

import (
	"seanime/internal/util/result"
	"sync"
	"sync/atomic"
)

type UnifiedBank struct {
	extensions  *result.Map[string, BaseExtension]
	subscribers *result.Map[string, *BankSubscriber]
	mu          sync.RWMutex
}

type BankSubscriber struct {
	id                     string
	extensionAddedCh       chan struct{}
	extensionRemovedCh     chan struct{}
	customSourcesChangedCh chan struct{}
	mu                     sync.Mutex
	closeOnce              sync.Once
	closed                 atomic.Bool
}

func NewUnifiedBank() *UnifiedBank {
	return &UnifiedBank{
		extensions:  result.NewMap[string, BaseExtension](),
		subscribers: result.NewMap[string, *BankSubscriber](),
		mu:          sync.RWMutex{},
	}
}

func (b *UnifiedBank) Lock() {
	b.mu.Lock()
}

func (b *UnifiedBank) Unlock() {
	b.mu.Unlock()
}

func (b *UnifiedBank) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.extensions = result.NewMap[string, BaseExtension]()
}

func (b *UnifiedBank) Subscribe(id string) *BankSubscriber {
	sub := &BankSubscriber{
		id:                     id,
		extensionAddedCh:       make(chan struct{}, 100),
		extensionRemovedCh:     make(chan struct{}, 100),
		customSourcesChangedCh: make(chan struct{}, 100),
	}
	b.subscribers.Set(id, sub)
	return sub
}

func (b *UnifiedBank) Unsubscribe(id string) {
	sub, ok := b.subscribers.Get(id)
	if !ok {
		return
	}
	sub.closeOnce.Do(func() {
		// Garceslab Anime: close under sub.mu, the lock notify holds while it sends. It used b.mu,
		// so a notification still pending from Set or Delete could send on a closed channel and
		// panic.
		sub.mu.Lock()
		sub.closed.Store(true)
		close(sub.extensionAddedCh)
		close(sub.extensionRemovedCh)
		close(sub.customSourcesChangedCh)
		sub.mu.Unlock()
	})
	b.subscribers.Delete(id)
	return
}

func (b *UnifiedBank) RemoveExternalExtensions() {
	b.mu.Lock()
	defer b.mu.Unlock()

	var ids []string
	b.extensions.Range(func(id string, ext BaseExtension) bool {
		if ext.GetManifestURI() != "builtin" {
			ids = append(ids, id)
		}
		return true
	})

	for _, id := range ids {
		b.Delete(id)
	}
}

func (b *UnifiedBank) Set(id string, ext BaseExtension) {
	// Add the extension to the map
	b.extensions.Set(id, ext)

	// Notify listeners that an extension has been added
	b.notifyAll(func(sub *BankSubscriber) {
		sub.notify(sub.extensionAddedCh, ext.GetType() == TypeCustomSource)
	})
}

func (b *UnifiedBank) Get(id string) (BaseExtension, bool) {
	//b.mu.RLock()
	//defer b.mu.RUnlock()
	return b.extensions.Get(id)
}

func (b *UnifiedBank) Delete(id string) {
	ext, ok := b.extensions.Get(id)
	if !ok {
		return
	}
	// Delete the extension from the map
	b.extensions.Delete(id)

	// Notify listeners that an extension has been removed
	b.notifyAll(func(sub *BankSubscriber) {
		sub.notify(sub.extensionRemovedCh, ext.GetType() == TypeCustomSource)
	})
}

// notifyAll signals the subscribers there are now, before returning.
//
// Garceslab Anime: Set and Delete notified from a goroutine, which could run after a newer
// subscriber had joined. That subscriber already saw the change when it read the bank, but was
// told about it again and reloaded for nothing (the custom source manager emptied its list, the
// torrent repository dropped its search caches; #72). notify never blocks, so the goroutine
// isn't needed.
func (b *UnifiedBank) notifyAll(f func(sub *BankSubscriber)) {
	b.subscribers.Range(func(_ string, sub *BankSubscriber) bool {
		f(sub)
		return true
	})
}

// notify signals a change on ch and, for a custom source, on customSourcesChangedCh.
//
// Garceslab Anime: the signals don't block. They only say "something changed" and listeners
// read the bank again, so a signal already waiting in the buffer is enough. A listener that
// never reads one of the channels (the custom source manager ignores added/removed) used to
// fill its buffer after 100 changes and leave every later notification blocked for good.
func (sub *BankSubscriber) notify(ch chan struct{}, customSource bool) {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	if sub.closed.Load() {
		return
	}
	select {
	case ch <- struct{}{}:
	default:
	}
	if customSource {
		select {
		case sub.customSourcesChangedCh <- struct{}{}:
		default:
		}
	}
}

func (b *UnifiedBank) GetExtensionMap() *result.Map[string, BaseExtension] {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.extensions
}

func (b *UnifiedBank) Range(f func(id string, ext BaseExtension) bool) {
	// No need to lock
	b.extensions.Range(f)
}

func (b *BankSubscriber) OnExtensionAdded() <-chan struct{} {
	return b.extensionAddedCh
}

func (b *BankSubscriber) OnExtensionRemoved() <-chan struct{} {
	return b.extensionRemovedCh
}

func (b *BankSubscriber) OnCustomSourcesChanged() <-chan struct{} {
	return b.customSourcesChangedCh
}

func (b *BankSubscriber) ID() string {
	return b.id
}

func GetExtension[T BaseExtension](bank *UnifiedBank, id string) (ret T, ok bool) {
	ext, ok := bank.extensions.Get(id)
	if !ok {
		return
	}

	ret, ok = ext.(T)
	return
}

func RangeExtensions[T BaseExtension](bank *UnifiedBank, f func(id string, ext T) bool) {
	bank.extensions.Range(func(id string, ext BaseExtension) bool {
		if typedExt, ok := ext.(T); ok {
			return f(id, typedExt)
		}
		return true
	})
}
