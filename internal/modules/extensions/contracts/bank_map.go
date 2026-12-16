package extension

import "sync"

// bankMap is the bank's concurrent map: Set, Get, Delete and Range behave exactly like
// util/result.Map over util.RWMutexMap, which the bank used before it moved here (a contracts
// package can't import legacy internal code; see docs/architecture/archtest.md). Range works on
// a copy of the keys taken under the read lock, so f may call Set or Delete; it skips keys
// deleted meanwhile and doesn't see keys added meanwhile.
type bankMap[K comparable, V any] struct {
	mu    sync.RWMutex
	items map[K]V
}

func newBankMap[K comparable, V any]() *bankMap[K, V] {
	return &bankMap[K, V]{}
}

func (m *bankMap[K, V]) Set(key K, value V) {
	m.mu.Lock()
	if m.items == nil {
		m.items = make(map[K]V)
	}
	m.items[key] = value
	m.mu.Unlock()
}

func (m *bankMap[K, V]) Get(key K) (value V, ok bool) {
	m.mu.RLock()
	value, ok = m.items[key]
	m.mu.RUnlock()
	return value, ok
}

func (m *bankMap[K, V]) Delete(key K) {
	m.mu.Lock()
	delete(m.items, key)
	m.mu.Unlock()
}

func (m *bankMap[K, V]) Range(f func(key K, value V) bool) {
	m.mu.RLock()
	keys := make([]K, 0, len(m.items))
	for k := range m.items {
		keys = append(keys, k)
	}
	m.mu.RUnlock()

	for _, k := range keys {
		v, ok := m.Get(k)
		if !ok {
			continue
		}
		if !f(k, v) {
			break
		}
	}
}
