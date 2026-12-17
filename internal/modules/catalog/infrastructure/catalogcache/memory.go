package catalogcache

import (
	"container/list"
	"sync"
	"time"
)

// entry is one cached answer: its JSON and when it expires. The JSON is decoded again on every
// read, so each caller gets its own copy (callers change what they get, see #181).
type entry struct {
	value     []byte
	fetchedAt time.Time
	expiresAt time.Time
}

// memory is L1: a small LRU of the most used answers, inside the process (lost on restart).
type memory struct {
	mu       sync.Mutex
	capacity int
	order    *list.List               // front: most recently used
	items    map[string]*list.Element // key -> element whose Value is *memoryItem
	evicted  uint64
}

type memoryItem struct {
	key string
	entry
}

func newMemory(capacity int) *memory {
	if capacity < 1 {
		capacity = 1
	}
	return &memory{capacity: capacity, order: list.New(), items: make(map[string]*list.Element)}
}

// get returns the entry of key (expired or not) and marks it as the most recently used.
func (m *memory) get(key string) (entry, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	el, ok := m.items[key]
	if !ok {
		return entry{}, false
	}
	m.order.MoveToFront(el)
	return el.Value.(*memoryItem).entry, true
}

// put adds or replaces the entry of key; the least recently used one goes when it is full.
func (m *memory) put(key string, e entry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if el, ok := m.items[key]; ok {
		el.Value.(*memoryItem).entry = e
		m.order.MoveToFront(el)
		return
	}
	m.items[key] = m.order.PushFront(&memoryItem{key: key, entry: e})
	for m.order.Len() > m.capacity {
		last := m.order.Back()
		m.order.Remove(last)
		delete(m.items, last.Value.(*memoryItem).key)
		m.evicted++
	}
}

// len returns how many entries it holds, and how many it has evicted so far.
func (m *memory) stats() (size int, evicted uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.order.Len(), m.evicted
}
