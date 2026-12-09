package eventbus

import (
	"errors"
	"reflect"
	"sync"

	"github.com/rs/zerolog"
)

// ErrClosed is returned by Subscribe after the bus was closed.
var ErrClosed = errors.New("eventbus: the bus is closed")

// Policy says what happens when a subscription's buffer is full (see the package doc).
type Policy int

const (
	// DropOldest drops the oldest buffered event to make room for the new one.
	DropOldest Policy = iota
	// KeepLatest keeps only the newest event that hasn't been read.
	KeepLatest
)

func (p Policy) String() string {
	switch p {
	case DropOldest:
		return "drop-oldest"
	case KeepLatest:
		return "keep-latest"
	}
	return "unknown"
}

// DefaultBuffer is the buffer size of a DropOldest subscription that asks for none.
const DefaultBuffer = 16

// Topic names a kind of event and its Go type. Declare one per event, next to the event type in
// the publisher's contracts package:
//
//	var StreamReady = eventbus.NewTopic[StreamReadyEvent]("playback.stream-ready")
type Topic[E any] struct {
	name string
}

// NewTopic returns the topic called name for events of type E. Two topics with the same name
// and the same E are the same topic.
func NewTopic[E any](name string) Topic[E] {
	return Topic[E]{name: name}
}

// Name returns the topic's name, as it appears in logs.
func (t Topic[E]) Name() string { return t.name }

// key identifies a topic inside the bus: its name and its event type, so two topics that share
// a name but not a type never see each other's events.
type key struct {
	name string
	typ  reflect.Type
}

func (t Topic[E]) key() key {
	return key{name: t.name, typ: reflect.TypeFor[E]()}
}

// Bus delivers events between modules. The zero value is not usable; call New.
type Bus struct {
	logger zerolog.Logger

	// mu is held for reading while an event is handed to the buffers (Publish) and for writing
	// to add or remove a subscription or close the bus, so a buffer is never closed in the middle
	// of a send.
	mu     sync.RWMutex
	closed bool
	subs   map[key]map[*subscription]struct{}
}

// New returns an empty bus that logs dropped events with logger.
func New(logger zerolog.Logger) *Bus {
	return &Bus{
		logger: logger,
		subs:   make(map[key]map[*subscription]struct{}),
	}
}

// Options configure a subscription.
type Options struct {
	// Name says who subscribes, for the logs ("subtranslate").
	Name string
	// Policy is what happens when the buffer is full.
	Policy Policy
	// Buffer is the number of events a DropOldest subscription holds (DefaultBuffer when 0 or
	// less). KeepLatest always holds one.
	Buffer int
}

// Publish hands event to every subscription of topic and returns; it never waits for a
// subscriber. After Close it does nothing.
func Publish[E any](b *Bus, topic Topic[E], event E) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return
	}
	for s := range b.subs[topic.key()] {
		s.deliver(event)
	}
}

// Subscribe starts receiving the events of topic published from now on.
func Subscribe[E any](b *Bus, topic Topic[E], opts Options) (*Subscription[E], error) {
	size := opts.Buffer
	if size <= 0 {
		size = DefaultBuffer
	}
	if opts.Policy == KeepLatest {
		size = 1
	}
	ch := make(chan E, size)
	s := &subscription{
		bus:    b,
		key:    topic.key(),
		name:   opts.Name,
		topic:  topic.name,
		policy: opts.Policy,
		send: func(v any) bool {
			select {
			case ch <- v.(E):
				return true
			default:
				return false
			}
		},
		dropOne: func() bool {
			select {
			case <-ch:
				return true
			default:
				return false
			}
		},
		close: func() { close(ch) },
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, ErrClosed
	}
	set := b.subs[s.key]
	if set == nil {
		set = make(map[*subscription]struct{})
		b.subs[s.key] = set
	}
	set[s] = struct{}{}
	return &Subscription[E]{s: s, ch: ch}, nil
}

// Close closes every subscription. Afterwards Publish does nothing and Subscribe fails with
// ErrClosed. It can be called more than once.
func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for _, set := range b.subs {
		for s := range set {
			s.closeLocked()
		}
	}
	b.subs = nil
}

// Subscription receives the events of one topic.
type Subscription[E any] struct {
	s  *subscription
	ch chan E
}

// C returns the channel the events arrive on. It is closed by Unsubscribe and by the bus's
// Close.
func (s *Subscription[E]) C() <-chan E { return s.ch }

// Dropped returns how many events this subscription lost because its buffer was full (for
// KeepLatest, how many were replaced by a newer one before being read).
func (s *Subscription[E]) Dropped() uint64 {
	s.s.mu.Lock()
	defer s.s.mu.Unlock()
	return s.s.dropped
}

// Unsubscribe stops the subscription and closes its channel. Nothing arrives after it returns.
// It can be called more than once.
func (s *Subscription[E]) Unsubscribe() {
	b := s.s.bus
	b.mu.Lock()
	defer b.mu.Unlock()
	if set := b.subs[s.s.key]; set != nil {
		delete(set, s.s)
		if len(set) == 0 {
			delete(b.subs, s.s.key)
		}
	}
	s.s.closeLocked()
}

// subscription is the part of a Subscription the bus keeps, without the event type.
type subscription struct {
	bus    *Bus
	key    key
	name   string
	topic  string
	policy Policy

	send    func(any) bool // put one event in the buffer if there is room
	dropOne func() bool    // take the oldest event out of the buffer, if any
	close   func()

	// mu makes "drop the oldest, then put the new one" one step when several publishers deliver
	// to this subscription at once, and guards dropped and closed.
	mu      sync.Mutex
	dropped uint64
	closed  bool
}

// deliver puts v in the buffer, applying the policy when it is full. Called with bus.mu held
// for reading, so the buffer can't be closed meanwhile.
func (s *subscription) deliver(v any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	// Only publishers (serialised by s.mu) add to the buffer and the reader only takes out, so
	// each failed send is followed by a drop that makes room, and the loop ends.
	for !s.send(v) {
		if s.dropOne() {
			s.dropped++
			s.logDrop()
		}
	}
}

// logDrop logs the first lost event and then every 100th, so a stuck subscriber can't flood
// the log. Called with s.mu held.
func (s *subscription) logDrop() {
	if s.dropped != 1 && s.dropped%100 != 0 {
		return
	}
	ev := s.bus.logger.Warn()
	if s.policy == KeepLatest {
		ev = s.bus.logger.Debug()
	}
	ev.Str("subscriber", s.name).
		Str("topic", s.topic).
		Str("policy", s.policy.String()).
		Uint64("dropped", s.dropped).
		Msg("eventbus: Subscriber buffer full, event dropped")
}

// closeLocked closes the buffer once. Called with bus.mu held for writing, so no Publish is
// delivering to it.
func (s *subscription) closeLocked() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	s.close()
}
