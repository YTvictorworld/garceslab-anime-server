package directstream

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mkvparser "seanime/internal/modules/playback/infrastructure/matroska"
	"seanime/internal/player"
	"seanime/internal/testutil/leakcheck"
	"seanime/internal/util"
	"seanime/internal/util/result"

	"github.com/samber/mo"
	"github.com/stretchr/testify/require"
)

// Regression tests (#336): a panic in one of the direct stream's background goroutines took the
// whole server down (net/http only recovers the handler's own goroutine). Each test makes one of
// them panic and checks that the process survives, the affected operation fails cleanly and
// nothing is left behind (no goroutine, no held lock).

const promptly = 5 * time.Second

// oneEventParser is a Matroska parser that sends one subtitle event and then waits until its
// subtitle stream is cancelled, like the real one on a long file.
type oneEventParser struct{}

func (oneEventParser) GetMetadata(context.Context) *mkvparser.Metadata { return nil }

func (oneEventParser) ExtractSubtitles(ctx context.Context, _ io.ReadSeekCloser, _ int64, _ int64, _ float64) (<-chan *mkvparser.SubtitleEvent, <-chan error, <-chan struct{}) {
	events := make(chan *mkvparser.SubtitleEvent, 1)
	events <- &mkvparser.SubtitleEvent{Text: "line", StartTime: 1, Duration: 1}
	return events, make(chan error), make(chan struct{})
}

// closeSignalReader reports when it is closed.
type closeSignalReader struct {
	closed chan struct{}
	once   sync.Once
}

func (r *closeSignalReader) Read([]byte) (int, error)       { return 0, io.EOF }
func (r *closeSignalReader) Seek(int64, int) (int64, error) { return 0, nil }
func (r *closeSignalReader) Close() error {
	r.once.Do(func() { close(r.closed) })
	return nil
}

// A subtitle event (subtitles come from files nobody checked) panics: only that subtitle stream
// must stop, closing its reader and leaving no goroutine behind.
func TestPanicOnASubtitleEventStopsOnlyItsSubtitleStream(t *testing.T) {
	baseline := leakcheck.Baseline(t)
	reader := &closeSignalReader{closed: make(chan struct{})}
	panicked := make(chan struct{})
	stream := &BaseStream{
		logger: util.NewLogger(),
		playbackInfo: &player.PlaybackInfo{
			MkvMetadataParser: mo.Some[mkvparser.Parser](oneEventParser{}),
		},
		activeSubtitleStreams: result.NewMap[string, *SubtitleStream](),
		subtitleEventHook: func(*mkvparser.SubtitleEvent) {
			close(panicked)
			panic("test: injected panic")
		},
	}

	stream.startSubtitleStreamP(stream, context.Background(), reader, 0, 0, subtitleRequest{})

	for what, ch := range map[string]chan struct{}{"the event never reached the stream": panicked, "the subtitle reader was never closed": reader.closed} {
		select {
		case <-ch:
		case <-time.After(promptly):
			t.Fatal(what)
		}
	}
	require.Eventually(t, func() bool {
		count := 0
		stream.activeSubtitleStreams.Range(func(string, *SubtitleStream) bool { count++; return true })
		return count == 0
	}, promptly, time.Millisecond, "the panicked subtitle stream is still registered")
	leakcheck.Goroutines(t, baseline)
}

// panickyStream is an eventStream whose ClientId panics once armed (the first call after that
// only), or whose LoadPlaybackInfo panics.
type panickyStream struct {
	eventStream
	armed       atomic.Bool
	calls       atomic.Int32
	panicOnLoad bool
}

func (s *panickyStream) ClientId() string {
	s.calls.Add(1)
	if s.armed.CompareAndSwap(true, false) {
		panic("test: injected panic")
	}
	return s.clientID
}

func (s *panickyStream) LoadPlaybackInfo() (*player.PlaybackInfo, error) {
	if s.panicOnLoad {
		panic("test: injected panic")
	}
	return s.playbackInfo, nil
}

// A player event panics while the playback lock is held: the event loop must release the lock and
// handle the next event (here, the player closing, which stops the stream).
func TestPanicHandlingAPlayerEventKeepsTheStreamLoopWorking(t *testing.T) {
	baseline := leakcheck.Baseline(t)
	manager, backend, core := newDirectstreamMpvTestManager(t)
	stream := &panickyStream{eventStream: eventStream{
		clientID:     "player-client",
		playbackInfo: &player.PlaybackInfo{ID: "current-playback-id", PlaybackType: player.PlaybackTypeTorrent},
		terminatedCh: make(chan struct{}),
	}}
	manager.currentStream = mo.Some[Stream](stream)
	manager.currentPlaybackId = "current-playback-id"
	manager.currentPlaybackClient = "player-client"

	activateMpvPlayback(t, backend, core, "player-client", "current-playback-id")
	// The loaded event reached the stream loop (it asks the stream's client): arm the panic for the
	// next event, the closing one, which asks it under the playback lock.
	require.Eventually(t, func() bool { return stream.calls.Load() >= 1 }, promptly, time.Millisecond)
	stream.armed.Store(true)
	sendMpvTerminated(backend, "player-client", "current-playback-id")
	require.Eventually(t, func() bool { return !stream.armed.Load() }, promptly, time.Millisecond, "the event did not panic")

	// The media core ended that session: play it again, and close it again.
	activateMpvPlayback(t, backend, core, "player-client", "current-playback-id")
	sendMpvTerminated(backend, "player-client", "current-playback-id")
	select {
	case <-stream.terminatedCh:
	case <-time.After(promptly):
		t.Fatal("the stream loop stopped handling player events after the panic (or kept the lock)")
	}

	shutdownMediacore(t, core)
	leakcheck.Goroutines(t, baseline)
}

// Loading a stream panics: the start must fail like a load error (the stream is unloaded and
// stopped), not take the server down or leave the stream half-loaded.
func TestPanicLoadingAStreamFailsTheStart(t *testing.T) {
	baseline := leakcheck.Baseline(t)
	manager, _, core := newDirectstreamMpvTestManager(t)
	stream := &panickyStream{panicOnLoad: true, eventStream: eventStream{
		clientID:     "player-client",
		terminatedCh: make(chan struct{}),
	}}
	require.True(t, manager.BeginOpenWithTarget("player-client", "opening", nil, PlaybackTargetVideoCore))

	go manager.loadStreamInBackground(stream)

	select {
	case <-stream.terminatedCh:
	case <-time.After(promptly):
		t.Fatal("the stream whose load panicked was never stopped")
	}
	manager.playbackMu.Lock()
	_, stillCurrent := manager.currentStream.Get()
	manager.playbackMu.Unlock()
	require.False(t, stillCurrent, "the stream whose load panicked is still the current one")

	shutdownMediacore(t, core)
	leakcheck.Goroutines(t, baseline)
}

// Review of #336: a panic while loadStream held the playback lock made the recovery's error path
// (preStreamError) take that lock again; it isn't reentrant, so the start deadlocked instead of
// failing. The lock must be released first, and the start must fail like a load error.
func TestPanicWhileLoadingAStreamHoldsTheLockFailsTheStart(t *testing.T) {
	baseline := leakcheck.Baseline(t)
	manager, _, core := newDirectstreamMpvTestManager(t)
	stream := &panickyStream{eventStream: eventStream{
		clientID:     "player-client",
		playbackInfo: &player.PlaybackInfo{ID: "playback-1", PlaybackType: player.PlaybackTypeTorrent},
		terminatedCh: make(chan struct{}),
	}}
	manager.loadStreamLockedHook = func() { panic("test: injected panic") }
	require.True(t, manager.BeginOpenWithTarget("player-client", "opening", nil, PlaybackTargetVideoCore))

	go manager.loadStreamInBackground(stream)

	select {
	case <-stream.terminatedCh:
	case <-time.After(promptly):
		t.Fatal("the start never failed: the recovery is stuck on the playback lock")
	}
	locked := make(chan struct{})
	go func() {
		manager.playbackMu.Lock()
		_, stillCurrent := manager.currentStream.Get()
		manager.playbackMu.Unlock()
		require.False(t, stillCurrent, "the stream whose load panicked is still the current one")
		close(locked)
	}()
	select {
	case <-locked:
	case <-time.After(promptly):
		t.Fatal("the playback lock was left held")
	}

	shutdownMediacore(t, core)
	leakcheck.Goroutines(t, baseline)
}
