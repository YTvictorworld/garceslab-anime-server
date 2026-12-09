package eventbus

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// The tests follow the delivery rules of doc.go, one or more per rule. When the bus changes,
// run them with: go test -race -count=500 ./internal/shared/eventbus/

type numberEvent struct {
	Publisher int
	Seq       int
}

var numbers = NewTopic[numberEvent]("test.numbers")

func newTestBus(t *testing.T) (*Bus, *bytes.Buffer) {
	t.Helper()
	var logs syncBuffer
	b := New(zerolog.New(&logs).Level(zerolog.DebugLevel))
	t.Cleanup(b.Close)
	return b, &logs.buf
}

// syncBuffer lets the bus log from several goroutines in the concurrent tests.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func subscribe[E any](t *testing.T, b *Bus, topic Topic[E], opts Options) *Subscription[E] {
	t.Helper()
	s, err := Subscribe(b, topic, opts)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	return s
}

// drain reads what is buffered right now, without waiting.
func drain[E any](s *Subscription[E]) []E {
	var out []E
	for {
		select {
		case e, ok := <-s.C():
			if !ok {
				return out
			}
			out = append(out, e)
		default:
			return out
		}
	}
}

func TestPublishIsInTheBufferWhenPublishReturns(t *testing.T) {
	b, _ := newTestBus(t)
	s := subscribe(t, b, numbers, Options{Name: "a"})
	s2 := subscribe(t, b, numbers, Options{Name: "b"})

	Publish(b, numbers, numberEvent{Seq: 1})

	// No waiting: the event must already be in both buffers.
	if got := len(s.C()); got != 1 {
		t.Fatalf("first subscription has %d events right after Publish, want 1", got)
	}
	if got := len(s2.C()); got != 1 {
		t.Fatalf("second subscription has %d events right after Publish, want 1", got)
	}
}

func TestOnlyEventsPublishedAfterSubscribeArrive(t *testing.T) {
	b, _ := newTestBus(t)
	Publish(b, numbers, numberEvent{Seq: 1}) // nobody listens: lost by design, not an error

	s := subscribe(t, b, numbers, Options{})
	Publish(b, numbers, numberEvent{Seq: 2})

	got := drain(s)
	if len(got) != 1 || got[0].Seq != 2 {
		t.Fatalf("got %+v, want only the event published after subscribing (Seq 2)", got)
	}
}

func TestTopicsAreSeparate(t *testing.T) {
	b, _ := newTestBus(t)
	type other struct{ Seq int }
	others := NewTopic[other]("test.others")
	// Same name as numbers, other type: a different topic.
	sameName := NewTopic[other]("test.numbers")

	sn := subscribe(t, b, numbers, Options{})
	so := subscribe(t, b, others, Options{})
	ss := subscribe(t, b, sameName, Options{})

	Publish(b, numbers, numberEvent{Seq: 1})
	Publish(b, others, other{Seq: 2})

	if got := drain(sn); len(got) != 1 || got[0].Seq != 1 {
		t.Errorf("numbers got %+v", got)
	}
	if got := drain(so); len(got) != 1 || got[0].Seq != 2 {
		t.Errorf("others got %+v", got)
	}
	if got := drain(ss); len(got) != 0 {
		t.Errorf("a topic with the same name but another event type got %+v", got)
	}
	if numbers.Name() != "test.numbers" {
		t.Errorf("Name() = %q", numbers.Name())
	}
}

func TestPublishNeverBlocksAndDropOldestKeepsTheNewest(t *testing.T) {
	b, logs := newTestBus(t)
	s := subscribe(t, b, numbers, Options{Name: "slow", Buffer: 3})

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 1; i <= 10; i++ { // nobody reads: the buffer of 3 fills up
			Publish(b, numbers, numberEvent{Seq: i})
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Publish blocked on a full buffer")
	}

	got := drain(s)
	if len(got) != 3 || got[0].Seq != 8 || got[1].Seq != 9 || got[2].Seq != 10 {
		t.Fatalf("buffer has %+v, want the newest three (8, 9, 10) in order", got)
	}
	if s.Dropped() != 7 {
		t.Fatalf("Dropped() = %d, want 7", s.Dropped())
	}
	// Never silently: the first drop is logged as a warning, with who and what.
	log := logs.String()
	if !strings.Contains(log, `"level":"warn"`) || !strings.Contains(log, `"subscriber":"slow"`) ||
		!strings.Contains(log, `"topic":"test.numbers"`) || !strings.Contains(log, `"dropped":1`) {
		t.Fatalf("drop not logged as expected: %s", log)
	}
}

func TestDropsAreLoggedFirstAndThenEveryHundredth(t *testing.T) {
	b, logs := newTestBus(t)
	s := subscribe(t, b, numbers, Options{Buffer: 1})
	for i := 0; i < 251; i++ {
		Publish(b, numbers, numberEvent{Seq: i})
	}
	if s.Dropped() != 250 {
		t.Fatalf("Dropped() = %d, want 250", s.Dropped())
	}
	if n := strings.Count(logs.String(), "event dropped"); n != 3 { // 1, 100, 200
		t.Fatalf("logged %d drops, want 3 (the 1st, 100th and 200th):\n%s", n, logs.String())
	}
}

func TestKeepLatestKeepsOnlyTheNewest(t *testing.T) {
	b, logs := newTestBus(t)
	s := subscribe(t, b, numbers, Options{Name: "state", Policy: KeepLatest, Buffer: 50})
	for i := 1; i <= 5; i++ {
		Publish(b, numbers, numberEvent{Seq: i})
	}
	got := drain(s)
	if len(got) != 1 || got[0].Seq != 5 {
		t.Fatalf("got %+v, want only the newest (Seq 5)", got)
	}
	if s.Dropped() != 4 {
		t.Fatalf("Dropped() = %d, want 4", s.Dropped())
	}
	// Replacing is what KeepLatest is for: counted and logged, but at debug level.
	if log := logs.String(); !strings.Contains(log, `"level":"debug"`) || strings.Contains(log, `"level":"warn"`) {
		t.Fatalf("keep-latest replacement not logged at debug level: %s", log)
	}
}

func TestOrderPerPublisherWithConcurrentPublishers(t *testing.T) {
	b, _ := newTestBus(t)
	const publishers, perPublisher = 4, 50
	// Big enough that nothing is dropped: the test is about order.
	s := subscribe(t, b, numbers, Options{Buffer: publishers * perPublisher})

	var wg sync.WaitGroup
	for p := 0; p < publishers; p++ {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			for i := 0; i < perPublisher; i++ {
				Publish(b, numbers, numberEvent{Publisher: p, Seq: i})
			}
		}(p)
	}
	wg.Wait()

	next := make([]int, publishers)
	for _, e := range drain(s) {
		if e.Seq != next[e.Publisher] {
			t.Fatalf("publisher %d: got Seq %d, want %d (out of order)", e.Publisher, e.Seq, next[e.Publisher])
		}
		next[e.Publisher]++
	}
	for p, n := range next {
		if n != perPublisher {
			t.Fatalf("publisher %d: %d events arrived, want %d", p, n, perPublisher)
		}
	}
}

func TestConcurrentPublishersOnAFullBufferNeverBlock(t *testing.T) {
	b, _ := newTestBus(t)
	s := subscribe(t, b, numbers, Options{Buffer: 2})
	const publishers, perPublisher = 4, 50

	var wg sync.WaitGroup
	for p := 0; p < publishers; p++ {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			for i := 0; i < perPublisher; i++ {
				Publish(b, numbers, numberEvent{Publisher: p, Seq: i})
			}
		}(p)
	}
	// A slow reader at the same time.
	readerDone := make(chan int)
	go func() {
		n := 0
		for range s.C() {
			n++
		}
		readerDone <- n
	}()
	wg.Wait()
	s.Unsubscribe()
	read := <-readerDone

	if total := uint64(read) + s.Dropped(); total != publishers*perPublisher {
		t.Fatalf("read %d + dropped %d = %d, want every event read or counted (%d)",
			read, s.Dropped(), total, publishers*perPublisher)
	}
}

func TestNothingArrivesAfterUnsubscribe(t *testing.T) {
	b, _ := newTestBus(t)
	s := subscribe(t, b, numbers, Options{})
	Publish(b, numbers, numberEvent{Seq: 1})
	s.Unsubscribe()
	Publish(b, numbers, numberEvent{Seq: 2})

	var got []numberEvent
	for e := range s.C() { // ends: Unsubscribe closed the channel
		got = append(got, e)
	}
	if len(got) != 1 || got[0].Seq != 1 {
		t.Fatalf("got %+v, want only Seq 1 (published before Unsubscribe)", got)
	}
	s.Unsubscribe() // a second call is harmless
}

// Unsubscribing while others publish must never panic with "send on closed channel" (#73).
func TestUnsubscribeWhilePublishing(t *testing.T) {
	b, _ := newTestBus(t)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for p := 0; p < 3; p++ {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				default:
					Publish(b, numbers, numberEvent{Publisher: p, Seq: i})
				}
			}
		}(p)
	}
	for i := 0; i < 20; i++ {
		s := subscribe(t, b, numbers, Options{Buffer: 1})
		if i%2 == 0 {
			<-s.C() // read one so a delivery is in flight around Unsubscribe
		}
		s.Unsubscribe()
		for range s.C() { // drains and ends: closed
		}
	}
	close(stop)
	wg.Wait()
}

func TestCloseClosesSubscriptionsAndStopsTheBus(t *testing.T) {
	b, _ := newTestBus(t)
	s := subscribe(t, b, numbers, Options{})
	b.Close()

	if _, ok := <-s.C(); ok {
		t.Fatal("subscription channel still open after Close")
	}
	Publish(b, numbers, numberEvent{Seq: 1}) // no-op, no panic
	if _, err := Subscribe(b, numbers, Options{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("Subscribe after Close: err = %v, want ErrClosed", err)
	}
	s.Unsubscribe() // after Close: harmless
	b.Close()       // a second call is harmless
}

func TestCloseWhilePublishing(t *testing.T) {
	b, _ := newTestBus(t)
	s := subscribe(t, b, numbers, Options{Buffer: 1})
	var wg sync.WaitGroup
	for p := 0; p < 3; p++ {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				Publish(b, numbers, numberEvent{Publisher: p, Seq: i})
			}
		}(p)
	}
	b.Close()
	wg.Wait()
	for range s.C() { // closed by Close: ends
	}
}

func TestPolicyString(t *testing.T) {
	for p, want := range map[Policy]string{DropOldest: "drop-oldest", KeepLatest: "keep-latest", Policy(9): "unknown"} {
		if got := p.String(); got != want {
			t.Errorf("Policy(%d).String() = %q, want %q", p, got, want)
		}
	}
}
