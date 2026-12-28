package sidechannel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	matroska "seanime/internal/modules/playback/contracts/matroska"

	"github.com/stretchr/testify/require"
)

// batch is one message the sink got.
type batch struct {
	client, playback string
	gen              int64
	seek             float64
	events           []*matroska.SubtitleEvent
}

type recordingSink struct {
	mu      sync.Mutex
	batches []batch
}

func (s *recordingSink) SubtitleEventsWithGen(client string, events []*matroska.SubtitleEvent, playback string, gen int64, seek float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.batches = append(s.batches, batch{client, playback, gen, seek, append([]*matroska.SubtitleEvent(nil), events...)})
}

func (s *recordingSink) all() []batch {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]batch(nil), s.batches...)
}

// texts are the texts sent in generation gen, in order.
func (s *recordingSink) texts(gen int64) []string {
	var out []string
	for _, b := range s.all() {
		if b.gen == gen {
			for _, e := range b.events {
				out = append(out, e.Text)
			}
		}
	}
	return out
}

// fakeReader records whether it was closed; Read blocks until Close when block is set.
type fakeReader struct {
	closed atomic.Bool
	block  chan struct{}
	once   sync.Once
}

func newFakeReader(block bool) *fakeReader {
	r := &fakeReader{}
	if block {
		r.block = make(chan struct{})
	}
	return r
}

func (r *fakeReader) Read(p []byte) (int, error) {
	if r.block != nil {
		<-r.block
		return 0, io.ErrClosedPipe
	}
	return 0, io.EOF
}
func (r *fakeReader) Seek(int64, int) (int64, error) { return 0, nil }
func (r *fakeReader) Close() error {
	r.closed.Store(true)
	r.once.Do(func() {
		if r.block != nil {
			close(r.block)
		}
	})
	return nil
}

// fakeParser emits its events like the Matroska parser: those ending before the seek target are
// skipped. pace waits between events; blockBeforeStart reads the reader before returning (the
// real parser's search for a cluster).
type fakeParser struct {
	metadata         *matroska.Metadata
	events           []*matroska.SubtitleEvent
	pace             time.Duration
	blockBeforeStart bool

	mu      sync.Mutex
	offsets []int64
}

func (p *fakeParser) GetMetadata(context.Context) *matroska.Metadata { return p.metadata }

func (p *fakeParser) ExtractSubtitles(ctx context.Context, r io.ReadSeekCloser, offset, backoff int64, seek float64) (<-chan *matroska.SubtitleEvent, <-chan error, <-chan struct{}) {
	p.mu.Lock()
	p.offsets = append(p.offsets, offset)
	p.mu.Unlock()
	if p.blockBeforeStart {
		_, _ = r.Read(make([]byte, 1))
	}
	events := make(chan *matroska.SubtitleEvent)
	errs := make(chan error, 1)
	started := make(chan struct{})
	close(started)
	go func() {
		defer close(events)
		defer close(errs)
		for _, e := range p.events {
			if e.StartTime+e.Duration < seek*1000 {
				continue
			}
			if p.pace > 0 {
				select {
				case <-time.After(p.pace):
				case <-ctx.Done():
					return
				}
			}
			ev := *e
			select {
			case events <- &ev:
			case <-ctx.Done():
				return
			}
		}
		errs <- nil
	}()
	return events, errs, started
}

func textEvent(i int, startSec float64) *matroska.SubtitleEvent {
	return &matroska.SubtitleEvent{TrackNumber: 3, Text: fmt.Sprintf("line %d", i), StartTime: startSec * 1000, Duration: 1500, CodecID: "S_TEXT/ASS",
		ExtraData: map[string]string{"style": "Default"}}
}

func textMetadata() *matroska.Metadata {
	return &matroska.Metadata{Duration: 60, SubtitleTracks: []*matroska.TrackInfo{{Number: 3, CodecID: "S_TEXT/ASS"}}}
}

type harness struct {
	parser  *fakeParser
	sink    *recordingSink
	ch      *Channel
	mu      sync.Mutex
	readers []*fakeReader
	block   bool
}

func newHarness(t *testing.T, p *fakeParser) *harness {
	t.Helper()
	h := &harness{parser: p, sink: &recordingSink{}}
	h.ch = New(Options{
		ClientID: "client-1", PlaybackID: "playback-1", Parser: p, Sink: h.sink,
		Open: func() (io.ReadSeekCloser, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			r := newFakeReader(h.block)
			h.readers = append(h.readers, r)
			return r, nil
		},
		FlushInterval: 10 * time.Millisecond,
		MaxBatch:      4,
	})
	t.Cleanup(h.ch.Close)
	return h
}

func (h *harness) waitTexts(t *testing.T, gen int64, n int) []string {
	t.Helper()
	require.Eventually(t, func() bool { return len(h.sink.texts(gen)) >= n }, 5*time.Second, time.Millisecond)
	return h.sink.texts(gen)
}

func TestSendsTheEventsFromTheStart(t *testing.T) {
	var events []*matroska.SubtitleEvent
	for i := range 10 {
		events = append(events, textEvent(i, float64(3*i)))
	}
	h := newHarness(t, &fakeParser{metadata: textMetadata(), events: events})
	gen := h.ch.Seek(0)
	require.EqualValues(t, 1, gen)
	got := h.waitTexts(t, gen, 10)
	require.Equal(t, []string{"line 0", "line 1", "line 2", "line 3", "line 4", "line 5", "line 6", "line 7", "line 8", "line 9"}, got)
	b := h.sink.all()
	require.Len(t, b[0].events, 1, "the first event goes out at once")
	for _, x := range b {
		require.Equal(t, "client-1", x.client)
		require.Equal(t, "playback-1", x.playback)
		require.LessOrEqual(t, len(x.events), 4)
	}
	require.Eventually(t, func() bool { return h.readers[0].closed.Load() }, time.Second, time.Millisecond,
		"the reader is closed once the file is read")
}

// Within a generation an event goes out once; after a seek (a new generation, for which the
// player clears its subtitles) the events from the new position go out again, even those sent
// before.
func TestDeduplicatesWithinAGenerationAndResendsAfterASeek(t *testing.T) {
	a, b, c := textEvent(1, 10), textEvent(2, 20), textEvent(3, 30)
	dup := *b
	dup.ExtraData = map[string]string{"style": "Default"}
	h := newHarness(t, &fakeParser{metadata: textMetadata(), events: []*matroska.SubtitleEvent{a, b, &dup, b, c}})

	g1 := h.ch.Seek(0)
	require.Equal(t, []string{"line 1", "line 2", "line 3"}, h.waitTexts(t, g1, 3))
	time.Sleep(50 * time.Millisecond)
	require.Len(t, h.sink.texts(g1), 3, "the repeated event went out once")

	g2 := h.ch.Seek(19)
	require.Equal(t, g1+1, g2)
	require.Equal(t, []string{"line 2", "line 3"}, h.waitTexts(t, g2, 2))
	for _, x := range h.sink.all() {
		if x.gen == g2 {
			require.EqualValues(t, 19, x.seek)
		}
	}
}

// A seek stops the older generation's reader, and nothing of it reaches the player once the
// newer generation started: the messages' generations never go down.
func TestNothingOfAnOlderGenerationAfterANewerOne(t *testing.T) {
	var events []*matroska.SubtitleEvent
	for i := range 200 {
		events = append(events, textEvent(i, float64(i)/4))
	}
	h := newHarness(t, &fakeParser{metadata: textMetadata(), events: events, pace: time.Millisecond})
	for i := range 20 {
		h.ch.Seek(float64(i))
		time.Sleep(time.Duration(i%4) * time.Millisecond)
	}
	last := h.ch.Seek(30)
	h.waitTexts(t, last, 50)
	var prev int64
	for _, b := range h.sink.all() {
		require.GreaterOrEqual(t, b.gen, prev, "a message of generation %d after one of %d", b.gen, prev)
		prev = b.gen
	}
	h.mu.Lock()
	readers := append([]*fakeReader(nil), h.readers...)
	h.mu.Unlock()
	for i, r := range readers[:len(readers)-1] {
		require.Eventually(t, r.closed.Load, time.Second, time.Millisecond, "reader %d closed", i)
	}
}

// Close returns once the reader stopped, even one waiting on the network before the parser
// watches its context (its search for a cluster): the reader is closed under it. Nothing is sent
// or read afterwards.
func TestCloseStopsAReaderWaitingOnTheNetwork(t *testing.T) {
	h := newHarness(t, &fakeParser{metadata: textMetadata(), events: []*matroska.SubtitleEvent{textEvent(1, 1)}, blockBeforeStart: true})
	h.block = true
	h.ch.Seek(5)
	require.Eventually(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.readers) == 1
	}, time.Second, time.Millisecond)

	done := make(chan struct{})
	go func() { h.ch.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close waited for a read on the network")
	}
	require.True(t, h.readers[0].closed.Load())
	require.Zero(t, h.ch.Seek(1), "a closed channel starts nothing")
	h.mu.Lock()
	require.Len(t, h.readers, 1)
	h.mu.Unlock()
}

// A file without subtitle tracks, or whose reader can't be opened, sends nothing.
func TestNothingToSend(t *testing.T) {
	h := newHarness(t, &fakeParser{metadata: &matroska.Metadata{Duration: 10}})
	h.ch.Seek(0)
	time.Sleep(30 * time.Millisecond)
	require.Empty(t, h.sink.all())
	require.Empty(t, h.readers)

	sink := &recordingSink{}
	ch := New(Options{Parser: &fakeParser{metadata: textMetadata(), events: []*matroska.SubtitleEvent{textEvent(1, 1)}}, Sink: sink,
		Open: func() (io.ReadSeekCloser, error) { return nil, errors.New("no") }})
	ch.Seek(0)
	ch.Close()
	require.Empty(t, sink.all())
}

func TestStartOffset(t *testing.T) {
	cues := []*matroska.CueInfo{{Time: 0, Position: 100}, {Time: 20e9, Position: 5000}, {Time: 10e9, Position: 2000}, {Time: 30e9, Position: 9000}}
	text := &matroska.Metadata{Duration: 60, Cues: cues, SubtitleTracks: []*matroska.TrackInfo{{CodecID: "S_TEXT/UTF8"}}}
	pgs := &matroska.Metadata{Duration: 60, Cues: cues, SubtitleTracks: []*matroska.TrackInfo{{CodecID: "S_TEXT/ASS"}, {CodecID: "S_HDMV/PGS"}}}
	for _, tc := range []struct {
		name    string
		meta    *matroska.Metadata
		size    int64
		seconds float64
		offset  int64
		backoff int64
	}{
		{"start", text, 0, 0, 0, 0},
		{"text, 25 s: the cue at 10 s (25 - 10 s preroll = 15)", text, 0, 25, 2000, 0},
		{"text, 40 s: the cue at 30 s", text, 0, 40, 9000, 0},
		{"text, 5 s: the first cue", text, 0, 5, 100, 0},
		{"image track, 50 s: the cue at 20 s (30 s preroll)", pgs, 0, 50, 5000, 0},
		{"image track, 25 s: the first cue", pgs, 0, 25, 100, 0},
		{"no Cues: proportional, with a backoff", &matroska.Metadata{Duration: 100, SubtitleTracks: text.SubtitleTracks}, 100 << 20, 60, 50 << 20, 1 << 20},
		{"no Cues near the end: before the last MiB", &matroska.Metadata{Duration: 100, SubtitleTracks: text.SubtitleTracks}, 100 << 20, 1000, 99 << 20, 1 << 20},
		{"no Cues, no size: the start", &matroska.Metadata{Duration: 100, SubtitleTracks: text.SubtitleTracks}, 0, 60, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			offset, backoff := StartOffset(tc.meta, tc.size, tc.seconds)
			require.Equal(t, tc.offset, offset)
			require.Equal(t, tc.backoff, backoff)
		})
	}
	require.EqualValues(t, 30, Preroll(pgs))
	require.EqualValues(t, 10, Preroll(text))
}

// Two channels of one playback id share its generation counter: the player drops batches of a
// lower generation than it last saw for that playback, so a channel made again (the session
// reopened) must not start over at 1.
func TestChannelsOfOnePlaybackShareTheirGenerations(t *testing.T) {
	counter := new(atomic.Int64)
	p := &fakeParser{metadata: textMetadata(), events: []*matroska.SubtitleEvent{textEvent(1, 1)}}
	sink := &recordingSink{}
	open := func() (io.ReadSeekCloser, error) { return newFakeReader(false), nil }
	first := New(Options{PlaybackID: "pb", Parser: p, Sink: sink, Open: open, Generations: counter})
	require.EqualValues(t, 1, first.Seek(0))
	require.EqualValues(t, 2, first.Seek(0))
	first.Close()
	second := New(Options{PlaybackID: "pb", Parser: p, Sink: sink, Open: open, Generations: counter})
	defer second.Close()
	require.EqualValues(t, 3, second.Seek(0))
	require.Eventually(t, func() bool { return len(sink.texts(3)) == 1 }, 5*time.Second, time.Millisecond)

	alone := New(Options{PlaybackID: "other", Parser: p, Sink: sink, Open: open})
	defer alone.Close()
	require.EqualValues(t, 1, alone.Seek(0), "without a shared counter a channel counts from 1")
}
