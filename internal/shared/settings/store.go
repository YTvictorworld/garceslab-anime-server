package settings

import "sync/atomic"

// Store holds the current value of a group of settings of type T. The zero Store is empty and
// ready to use; it must not be copied after first use.
type Store[T any] struct {
	current atomic.Pointer[T]
}

// NewStore returns an empty store.
func NewStore[T any]() *Store[T] {
	return &Store[T]{}
}

// Get returns the current value, or nil if nothing was set (or nil was set last).
func (s *Store[T]) Get() *T {
	return s.current.Load()
}

// Set replaces the current value with v for every later Get; nil empties the store. The caller
// must not change v afterwards.
func (s *Store[T]) Set(v *T) {
	s.current.Store(v)
}

// CompareAndSwap stores next only if the store still holds old (the same pointer) and reports
// whether it did. It lets a reader replace the value it read without overwriting a newer Set.
func (s *Store[T]) CompareAndSwap(old, next *T) bool {
	return s.current.CompareAndSwap(old, next)
}
